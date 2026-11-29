import XCTest
@testable import GamePlayerCore

final class PlayerHostGenerationStoreTests: XCTestCase {
    func testDelayedAcquisitionCannotReplaceSuccessor() async throws {
        let store = PlayerHostGenerationStore(state: [String]())
        let newest = await store.begin(sequence: 2) { $0.append("new") }
        let token = try XCTUnwrap(newest)
        let old = await store.begin(sequence: 1) { $0.append("old") }
        let duplicate = await store.begin(sequence: 2) { $0.append("duplicate") }
        let applied = await store.apply(token) { $0.append("input") }
        let log = await store.inspect { $0 }
        XCTAssertNil(old)
        XCTAssertNil(duplicate)
        XCTAssertTrue(applied)
        XCTAssertEqual(log, ["new", "input"])
    }

    func testRetirementPreservesHighWaterAndRejectsOldEffects() async throws {
        let store = PlayerHostGenerationStore(state: [String]())
        let first = await store.begin(sequence: 1) { $0.append("first") }
        let old = try XCTUnwrap(first)
        let second = await store.begin(sequence: 2) { $0.append("second") }
        let current = try XCTUnwrap(second)
        let oldApply = await store.apply(old) { $0.append("old effect") }
        let oldRetire = await store.retire(old) { $0.append("old stop") }
        let retired = await store.retire(current) { $0.append("stop") }
        let duplicateRetire = await store.retire(current) { $0.append("duplicate stop") }
        let lateApply = await store.apply(current) { $0.append("late effect") }
        let replay = await store.begin(sequence: 2) { $0.append("replay") }
        let third = await store.begin(sequence: 3) { $0.append("third") }
        let log = await store.inspect { $0 }
        XCTAssertFalse(oldApply)
        XCTAssertFalse(oldRetire)
        XCTAssertTrue(retired)
        XCTAssertFalse(duplicateRetire)
        XCTAssertFalse(lateApply)
        XCTAssertNil(replay)
        XCTAssertNotNil(third)
        XCTAssertEqual(log, ["first", "second", "stop", "third"])
    }

    func testZeroAndExhaustedSequenceCannotAcquire() async throws {
        let store = PlayerHostGenerationStore(state: 0)
        let zero = await store.begin(sequence: 0) { $0 += 100 }
        let max = await store.begin(sequence: UInt64.max) { $0 += 1 }
        let token = try XCTUnwrap(max)
        let retired = await store.retire(token) { $0 += 1 }
        let wrapped = await store.begin(sequence: 1) { $0 += 100 }
        let duplicate = await store.begin(sequence: UInt64.max) { $0 += 100 }
        let count = await store.inspect { $0 }
        XCTAssertNil(zero)
        XCTAssertTrue(retired)
        XCTAssertNil(wrapped)
        XCTAssertNil(duplicate)
        XCTAssertEqual(count, 2)
    }

    func testTokensCannotCrossStoreBoundaries() async throws {
        let left = PlayerHostGenerationStore(state: 0)
        let right = PlayerHostGenerationStore(state: 0)
        let leftGeneration = await left.begin(sequence: 1) { $0 += 1 }
        let rightGeneration = await right.begin(sequence: 1) { $0 += 1 }
        let foreign = try XCTUnwrap(leftGeneration)
        let local = try XCTUnwrap(rightGeneration)
        let rejected = await right.apply(foreign) { $0 += 100 }
        let rejectedRetire = await right.retire(foreign) { $0 += 100 }
        let accepted = await right.apply(local) { $0 += 1 }
        let count = await right.inspect { $0 }
        XCTAssertFalse(rejected)
        XCTAssertFalse(rejectedRetire)
        XCTAssertTrue(accepted)
        XCTAssertEqual(count, 2)
    }

    func testStopBeforeDelayedLaunchFencesAcquisitionEvenWhenIdle() async throws {
        let store = PlayerHostGenerationStore(state: [String]())
        let stop = await store.fenceStop(sequence: 2) { $0.append("unexpected cleanup") }
        let delayed = await store.begin(sequence: 1) { $0.append("obsolete start") }
        let third = await store.begin(sequence: 3) { $0.append("new start") }
        let token = try XCTUnwrap(third)
        let staleStop = await store.fenceStop(sequence: 2) { $0.append("stale cleanup") }
        let currentStop = await store.fenceStop(sequence: 4) { $0.append("cleanup") }
        let duplicateStop = await store.fenceStop(sequence: 4) { $0.append("duplicate cleanup") }
        let staleEffect = await store.apply(token) { $0.append("stale effect") }
        let log = await store.inspect { $0 }
        XCTAssertTrue(stop)
        XCTAssertNil(delayed)
        XCTAssertFalse(staleStop)
        XCTAssertTrue(currentStop)
        XCTAssertFalse(duplicateStop)
        XCTAssertFalse(staleEffect)
        XCTAssertEqual(log, ["new start", "cleanup"])
    }
}
