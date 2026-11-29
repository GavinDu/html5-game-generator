/// Effect admission, not acknowledgement of payload equality or a retry policy.
enum PlayerHostOrderedCommandAdmission: Equatable, Sendable {
    case applied, staleOwner, invalidZero, pastOrdinal, gap, exhausted
}

/// One value per admitted host generation. Ordinals start at one and never
/// wrap. Only exact-next admission advances the sequence; rejected commands
/// never consume an ordinal or mutate the runtime.
struct PlayerHostOrderedCommandSequence {
    private(set) var lastApplied: UInt64

    init(lastApplied: UInt64 = 0) { self.lastApplied = lastApplied }

    mutating func admit(_ ordinal: UInt64) -> PlayerHostOrderedCommandAdmission {
        guard ordinal != 0 else { return .invalidZero }
        guard lastApplied < UInt64.max else { return .exhausted }
        guard ordinal > lastApplied else { return .pastOrdinal }
        guard ordinal == lastApplied + 1 else { return .gap }
        lastApplied = ordinal
        return .applied
    }
}
