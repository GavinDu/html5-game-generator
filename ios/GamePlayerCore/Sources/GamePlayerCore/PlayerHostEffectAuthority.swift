import Foundation

/// Host-local authority for synchronous side-effect admission. Store one
/// instance in the isolation domain that owns the runtime being mutated.
/// A token checked before an await is not a reservation: recheck at the
/// actual mutation. Never copy this value into an asynchronous operation.
struct PlayerHostEffectAuthority {
    struct Generation: Equatable, Sendable {
        fileprivate let id: UUID
        fileprivate init() { id = UUID() }
    }

    private(set) var current: Generation?

    /// Revokes all old command authority immediately. Does not itself
    /// terminate or reclaim an old runtime; the host must own that work.
    mutating func beginGeneration() -> Generation {
        let generation = Generation()
        current = generation
        return generation
    }

    /// The closure must be synchronous and must perform its actual effect
    /// in the same isolation domain, not enqueue work for later execution.
    @discardableResult
    mutating func apply(_ generation: Generation, effect: () -> Void) -> Bool {
        guard current == generation else { return false }
        effect()
        return true
    }

    /// Revoke before executing exact-generation synchronous retirement.
    /// A stale or duplicate retirement has no effect on the current owner.
    @discardableResult
    mutating func retire(_ generation: Generation, effect: () -> Void) -> Bool {
        guard current == generation else { return false }
        current = nil
        effect()
        return true
    }
}
