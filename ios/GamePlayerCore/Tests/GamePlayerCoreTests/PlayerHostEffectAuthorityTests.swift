import XCTest
@testable import GamePlayerCore

final class PlayerHostEffectAuthorityTests: XCTestCase {
    func testOldCommandsCannotMutateSuccessor() {
        var authority = PlayerHostEffectAuthority()
        let old = authority.beginGeneration()
        var effects: [String] = []
        XCTAssertTrue(authority.apply(old) { effects.append("old-start") })
        let successor = authority.beginGeneration()
        XCTAssertNotEqual(old, successor)
        for command in ["start", "pause", "resume", "input", "stop"] {
            XCTAssertFalse(authority.apply(old) { effects.append(command) })
        }
        XCTAssertFalse(authority.retire(old) { effects.append("old-retire") })
        XCTAssertEqual(authority.current, successor)
        XCTAssertTrue(authority.apply(successor) { effects.append("new-start") })
        XCTAssertEqual(effects, ["old-start", "new-start"])
    }

    func testSameGenerationEffectsAndIdempotentRetirement() {
        var authority = PlayerHostEffectAuthority()
        let generation = authority.beginGeneration()
        var effects: [String] = []
        for command in ["start", "input", "pause", "resume", "input"] {
            XCTAssertTrue(authority.apply(generation) { effects.append(command) })
        }
        XCTAssertTrue(authority.retire(generation) { effects.append("stop") })
        XCTAssertNil(authority.current)
        XCTAssertFalse(authority.retire(generation) { effects.append("duplicate") })
        XCTAssertFalse(authority.apply(generation) { effects.append("late-input") })
        XCTAssertEqual(effects, ["start", "input", "pause", "resume", "input", "stop"])
    }

    func testRepeatedReplacementsRejectEveryPriorGeneration() {
        var authority = PlayerHostEffectAuthority()
        var retired: [PlayerHostEffectAuthority.Generation] = []
        var accepted = 0
        for _ in 0..<160 {
            let current = authority.beginGeneration()
            for old in retired {
                XCTAssertFalse(authority.apply(old) { accepted += 1 })
                XCTAssertFalse(authority.retire(old) { accepted += 1 })
            }
            XCTAssertTrue(authority.apply(current) { accepted += 1 })
            retired.append(current)
        }
        XCTAssertEqual(accepted, 160)
    }
}
