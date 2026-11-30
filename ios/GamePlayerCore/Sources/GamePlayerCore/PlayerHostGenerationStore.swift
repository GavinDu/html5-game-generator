import Foundation

/// Internal host-owned effect boundary. A single coordinator must allocate
/// strictly increasing, nonzero sequences for this store's entire lifetime.
/// Never wrap or reset the sequence on stop. A token alone cannot establish
/// the order of asynchronous acquisition requests.
///
/// State and effects must stay in this isolation domain. Use value-owned
/// state; closures must perform the actual mutation synchronously, never
/// enqueue a later side effect or export mutable runtime references.
actor PlayerHostGenerationStore<State: Sendable> {
    typealias Generation = PlayerHostEffectAuthority.Generation
    private var authority = PlayerHostEffectAuthority()
    private var highWater: UInt64 = 0
    private var orderedCommands = PlayerHostOrderedCommandSequence()
    private var state: State

    init(state: State) { self.state = state }

    /// Reject delayed or duplicate acquisitions, even after retirement.
    /// Revoke previous authority before replacing state synchronously.
    func begin(sequence: UInt64, effect: @Sendable (inout State) -> Void) -> Generation? {
        // The terminal sequence belongs exclusively to stop, even if a
        // caller bypasses the coordinator allocator.
        guard sequence > highWater, sequence < UInt64.max else { return nil }
        highWater = sequence
        let generation = authority.beginGeneration()
        orderedCommands = PlayerHostOrderedCommandSequence()
        effect(&state)
        return generation
    }

    @discardableResult
    func apply(_ generation: Generation, effect: @Sendable (inout State) -> Void) -> Bool {
        guard authority.current == generation else { return false }
        effect(&state)
        return true
    }

    /// Ordered semantic effects must use this boundary, not unsequenced apply.
    /// This is admission, not a queue: gaps are explicit and never buffered,
    /// and a past ordinal does not acknowledge an identical payload.
    func applyOrdered(
        _ generation: Generation, ordinal: UInt64,
        effect: @Sendable (inout State) -> Void
    ) -> PlayerHostOrderedCommandAdmission {
        guard authority.current == generation else { return .staleOwner }
        let decision = orderedCommands.admit(ordinal)
        if decision == .applied { effect(&state) }
        return decision
    }

    @discardableResult
    func retire(_ generation: Generation, effect: @Sendable (inout State) -> Void) -> Bool {
        guard authority.retire(generation, effect: {}) else { return false }
        effect(&state)
        return true
    }

    /// A stop may arrive before its earlier launch acquisition. Advance
    /// the same ordered fence even when no generation is currently owned.
    /// Cleanup runs once only for an active generation.
    @discardableResult
    func fenceStop(sequence: UInt64, effect: @Sendable (inout State) -> Void) -> Bool {
        guard sequence > highWater else { return false }
        highWater = sequence
        if let current = authority.current {
            _ = authority.retire(current, effect: {})
            effect(&state)
        }
        return true
    }

    /// Read-only projection of value-owned state; do not return mutable
    /// runtime references. Useful for bounded diagnostics and tests.
    func inspect<Result: Sendable>(_ projection: @Sendable (State) -> Result) -> Result {
        projection(state)
    }
}
