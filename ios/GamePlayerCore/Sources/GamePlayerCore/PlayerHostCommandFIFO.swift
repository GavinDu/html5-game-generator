import Foundation

/// Coordinator-local admission ledger, not a transport or a host stop fence.
/// Own exactly one instance per generation in a single isolation domain.
/// Do not copy into tasks; only dispatch values and tickets may escape.
struct PlayerHostCommandFIFO<Command: Sendable> {
    static var capacity: Int { 64 }

    struct Ticket: Equatable, Sendable {
        fileprivate let generation: UUID
        let ordinal: UInt64
    }

    struct Dispatch: Sendable {
        let ticket: Ticket
        let command: Command
    }

    enum State: Equatable { case accepting, quarantined, retired }
    enum Admission: Equatable {
        case accepted(ordinal: UInt64), full, closed, exhausted
    }
    enum Outcome: Equatable, Sendable { case applied, notApplied, unknown }
    enum Resolution: Equatable { case acknowledged, quarantined, stale }

    private let generation = UUID()
    private(set) var state: State = .accepting
    private var lastIssued: UInt64
    private var pending: [Dispatch] = []
    private var inFlight: Ticket?

    /// Nonzero starting ordinal is reserved for boundary tests.
    init(lastIssued: UInt64 = 0) { self.lastIssued = lastIssued }

    var outstandingCount: Int { pending.count + (inFlight == nil ? 0 : 1) }

    mutating func enqueue(_ command: Command) -> Admission {
        guard state == .accepting else { return .closed }
        guard outstandingCount < Self.capacity else { return .full }
        guard lastIssued < UInt64.max else { return .exhausted }
        lastIssued += 1
        let ticket = Ticket(generation: generation, ordinal: lastIssued)
        pending.append(Dispatch(ticket: ticket, command: command))
        return .accepted(ordinal: lastIssued)
    }

    /// Only one command may leave the queue before its exact acknowledgement.
    mutating func next() -> Dispatch? {
        guard state == .accepting, inFlight == nil, !pending.isEmpty else { return nil }
        let dispatch = pending.removeFirst()
        inFlight = dispatch.ticket
        return dispatch
    }

    /// Only a positively applied exact ticket advances dispatch. A refusal or
    /// uncertain result can leave a receiver ordinal gap; fail closed rather
    /// than guessing, retrying, or reporting queued commands as successful.
    mutating func resolve(_ ticket: Ticket, outcome: Outcome) -> Resolution {
        guard state == .accepting, inFlight == ticket else { return .stale }
        inFlight = nil
        if outcome == .applied { return .acknowledged }
        state = .quarantined
        pending.removeAll(keepingCapacity: false)
        return .quarantined
    }

    /// Clears local references only. An escaped command may still execute;
    /// host-side generation fencing and physical retirement remain mandatory.
    mutating func retire() {
        state = .retired
        inFlight = nil
        pending.removeAll(keepingCapacity: false)
    }
}
