import XCTest
@testable import GamePlayerCore

final class PlayerHostOrderedCommandTests: XCTestCase {
    func testPureOrdinalBoundaryAndExhaustion() {
        var sequence = PlayerHostOrderedCommandSequence(lastApplied: UInt64.max - 2)
        XCTAssertEqual(sequence.admit(0), .invalidZero)
        XCTAssertEqual(sequence.admit(UInt64.max), .gap)
        XCTAssertEqual(sequence.lastApplied, UInt64.max - 2)
        XCTAssertEqual(sequence.admit(UInt64.max - 1), .applied)
        XCTAssertEqual(sequence.admit(UInt64.max - 1), .pastOrdinal)
        XCTAssertEqual(sequence.admit(UInt64.max), .applied)
        XCTAssertEqual(sequence.admit(1), .exhausted)
        XCTAssertEqual(sequence.admit(UInt64.max), .exhausted)
        XCTAssertEqual(sequence.lastApplied, UInt64.max)
    }

    func testGapArrivesBeforeSuspendedPredecessorWithoutEffectOrBuffering() async throws {
        let store = PlayerHostGenerationStore(state: [String]())
        let generation = await store.begin(sequence: 1) { $0.append("start") }
        let owner = try XCTUnwrap(generation)
        let (gate, release) = AsyncStream<Void>.makeStream()
        let delayed = Task {
            for await _ in gate {
                return await store.applyOrdered(owner, ordinal: 1) { $0.append("first") }
            }
            return PlayerHostOrderedCommandAdmission.staleOwner
        }
        let gap = await store.applyOrdered(owner, ordinal: 2) { $0.append("must not execute") }
        let before = await store.inspect { $0 }
        release.yield(())
        release.finish()
        let first = await delayed.value
        let past = await store.applyOrdered(owner, ordinal: 1) { $0.append("duplicate") }
        let zero = await store.applyOrdered(owner, ordinal: 0) { $0.append("zero") }
        let after = await store.inspect { $0 }
        XCTAssertEqual(gap, .gap)
        XCTAssertEqual(before, ["start"])
        XCTAssertEqual(first, .applied)
        XCTAssertEqual(past, .pastOrdinal)
        XCTAssertEqual(zero, .invalidZero)
        XCTAssertEqual(after, ["start", "first"])
    }

    func testRejectedAcquisitionDoesNotResetCurrentOrdinal() async throws {
        let store = PlayerHostGenerationStore(state: [String]())
        let generation = await store.begin(sequence: 2) { $0.append("start") }
        let owner = try XCTUnwrap(generation)
        let first = await store.applyOrdered(owner, ordinal: 1) { $0.append("one") }
        let rejected = await store.begin(sequence: 1) { $0.append("obsolete") }
        let duplicate = await store.begin(sequence: 2) { $0.append("duplicate start") }
        let past = await store.applyOrdered(owner, ordinal: 1) { $0.append("duplicate") }
        let second = await store.applyOrdered(owner, ordinal: 2) { $0.append("two") }
        let log = await store.inspect { $0 }
        XCTAssertEqual(first, .applied)
        XCTAssertNil(rejected)
        XCTAssertNil(duplicate)
        XCTAssertEqual(past, .pastOrdinal)
        XCTAssertEqual(second, .applied)
        XCTAssertEqual(log, ["start", "one", "two"])
    }

    func testReplacementForeignOwnerAndStopNeverConsumeSuccessorOrdinal() async throws {
        let store = PlayerHostGenerationStore(state: [String]())
        let other = PlayerHostGenerationStore(state: 0)
        let first = await store.begin(sequence: 1) { $0.append("old") }
        let old = try XCTUnwrap(first)
        let prior = await store.applyOrdered(old, ordinal: 1) { $0.append("old one") }
        let second = await store.begin(sequence: 2) { $0.append("new") }
        let current = try XCTUnwrap(second)
        let foreignGeneration = await other.begin(sequence: 2) { $0 += 1 }
        let foreign = try XCTUnwrap(foreignGeneration)
        let stale = await store.applyOrdered(old, ordinal: 1) { $0.append("stale") }
        let crossStore = await store.applyOrdered(foreign, ordinal: 1) { $0.append("foreign") }
        let accepted = await store.applyOrdered(current, ordinal: 1) { $0.append("new one") }
        let stopped = await store.fenceStop(sequence: 3) { $0.append("stop") }
        let late = await store.applyOrdered(current, ordinal: 2) { $0.append("late") }
        let log = await store.inspect { $0 }
        XCTAssertEqual(prior, .applied)
        XCTAssertEqual(stale, .staleOwner)
        XCTAssertEqual(crossStore, .staleOwner)
        XCTAssertEqual(accepted, .applied)
        XCTAssertTrue(stopped)
        XCTAssertEqual(late, .staleOwner)
        XCTAssertEqual(log, ["old", "old one", "new", "new one", "stop"])
    }
}
