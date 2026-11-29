/// Coordinator-local sequence allocator for one host store's entire lifetime.
/// Reserve synchronously in the coordinator's isolation domain before awaiting
/// any host operation. Do not copy/reset the allocator while that store lives.
/// A sequence is authority ordering, not a gameplay tick or an acknowledgement.
struct PlayerHostCommandSequence {
    private(set) var lastIssued: UInt64

    /// Nonzero initial high water supports boundary tests. The production
    /// coordinator must initialize once alongside a newly owned host store.
    init(lastIssued: UInt64 = 0) {
        self.lastIssued = lastIssued
    }

    /// Reserve the last representable value for terminal retirement, never
    /// admit a launch that could not later be fenced by a newer stop.
    mutating func reserveLaunch() -> UInt64? {
        guard lastIssued < UInt64.max - 1 else { return nil }
        lastIssued += 1
        return lastIssued
    }

    /// An idle stop also orders against an earlier suspended launch.
    /// At exhaustion the caller must not reset this domain or mint another
    /// launch; delivery/retry of the final fence belongs to the host owner.
    mutating func reserveStop() -> UInt64? {
        guard lastIssued < UInt64.max else { return nil }
        lastIssued += 1
        return lastIssued
    }
}
