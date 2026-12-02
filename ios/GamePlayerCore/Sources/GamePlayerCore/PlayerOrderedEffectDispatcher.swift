/// Internal value-owned host adapter. One private store and one sequence
/// domain for its entire lifetime. Effects MUST mutate value state inline;
/// never enqueue external work or export mutable references from the store.
actor PlayerOrderedEffectDispatcher<State: Sendable> {
    typealias Effect = @Sendable (inout State) -> Void
    typealias Owner = PlayerHostGenerationStore<State>.Generation
    typealias Queue = PlayerHostCommandFIFO<Effect>

    enum Result: Equatable, Sendable {
        case applied(UInt64), notApplied, uncertain, full, exhausted, unavailable
    }

    private let store: PlayerHostGenerationStore<State>
    // Optional internal test seam; not a host effect or a production scheduler.
    private let beforeDispatch: @Sendable () async -> Void
    private var sequence = PlayerHostCommandSequence()
    private var epoch: UInt64 = 0
    private var owner: Owner?
    private var queue: Queue?
    private var waiters: [UInt64: CheckedContinuation<Result, Never>] = [:]
    private var inFlight: UInt64?
    private var draining = false

    init(state: State, beforeDispatch: @escaping @Sendable () async -> Void = {}) {
        store = PlayerHostGenerationStore(state: state)
        self.beforeDispatch = beforeDispatch
    }

    /// Begin synchronously revokes local admission before the store hop.
    /// Returns the opaque owner only for an admitted, still-current begin.
    /// A superseded result never installs a new local queue. The store
    /// separately fences out-of-order acquisitions at actual mutation.
    func begin(effect: @escaping Effect) async -> Owner? {
        guard !Task.isCancelled, let next = sequence.reserveLaunch() else { return nil }
        retireLocal()
        epoch = next
        let admitted = await store.begin(sequence: next, effect: effect)
        guard epoch == next, let admitted else { return nil }
        owner = admitted
        queue = Queue()
        return admitted
    }

    /// True means this exact stop fence was accepted and remains current,
    /// not that any external renderer, GPU or asynchronous host has stopped.
    func stop(effect: @escaping Effect) async -> Bool {
        guard let next = sequence.reserveStop() else { return false }
        retireLocal()
        epoch = next
        let accepted = await store.fenceStop(sequence: next, effect: effect)
        return accepted && epoch == next
    }

    /// A cancelled caller before admission is rejected. Once admitted, the
    /// command belongs to this generation, not the caller task; cancellation
    /// is not an acknowledgement or proof of nonexecution.
    /// The producer must capture its originating owner before suspension.
    /// Never infer it from the current session at late admission.
    func submit(owner expectedOwner: Owner, _ effect: @escaping Effect) async -> Result {
        guard !Task.isCancelled, let owner, owner == expectedOwner,
              queue != nil else { return .unavailable }
        let admittedEpoch = epoch
        return await withCheckedContinuation { continuation in
            guard let admission = queue?.enqueue(effect) else {
                continuation.resume(returning: .unavailable)
                return
            }
            switch admission {
            case .accepted(let ordinal):
                waiters[ordinal] = continuation
                if !draining {
                    draining = true
                    Task { await self.drain(epoch: admittedEpoch, owner: owner) }
                }
            case .full: continuation.resume(returning: .full)
            case .exhausted: continuation.resume(returning: .exhausted)
            case .closed: continuation.resume(returning: .unavailable)
            }
        }
    }

    private func drain(epoch expected: UInt64, owner expectedOwner: Owner) async {
        while epoch == expected, owner == expectedOwner {
            guard let item = queue?.next() else {
                draining = false
                return
            }
            let ordinal = item.ticket.ordinal
            inFlight = ordinal
            await beforeDispatch()
            guard epoch == expected, owner == expectedOwner else { return }
            let result = await store.applyOrdered(expectedOwner, ordinal: ordinal, effect: item.command)
            guard epoch == expected, owner == expectedOwner else { return }
            let applied = result == .applied
            let resolution = queue?.resolve(item.ticket, outcome: applied ? .applied : .notApplied)
            inFlight = nil
            let waiter = waiters.removeValue(forKey: ordinal)
            if applied && resolution == .acknowledged {
                waiter?.resume(returning: .applied(ordinal))
            } else {
                // A contradictory local acknowledgement is uncertain, not a
                // license to replay. A receiver rejection made no mutation.
                waiter?.resume(returning: applied ? .uncertain : .notApplied)
                retireLocal()
                return
            }
        }
    }

    private func retireLocal() {
        queue?.retire()
        queue = nil
        owner = nil
        draining = false
        let escaped = inFlight
        inFlight = nil
        let retired = waiters
        waiters.removeAll(keepingCapacity: false)
        for (ordinal, waiter) in retired {
            waiter.resume(returning: ordinal == escaped ? .uncertain : .notApplied)
        }
    }

    func inspect<T: Sendable>(_ projection: @escaping @Sendable (State) -> T) async -> T {
        await store.inspect(projection)
    }
}
