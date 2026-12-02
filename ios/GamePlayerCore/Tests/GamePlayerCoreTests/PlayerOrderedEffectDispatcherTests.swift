import XCTest
@testable import GamePlayerCore

final class PlayerOrderedEffectDispatcherTests: XCTestCase {
    func testActualEffectsFollowReturnedOrdinalsUnderConcurrentAdmission() async throws {
        let dispatcher = PlayerOrderedEffectDispatcher(state: [Int]())
        let begun = await dispatcher.begin { $0 = [0] }
        let owner = try XCTUnwrap(begun)
        let receipts = await withTaskGroup(of: (Int, PlayerOrderedEffectDispatcher<[Int]>.Result).self) { group in
            for value in 1...16 {
                group.addTask {
                    let receipt = await dispatcher.submit(owner: owner) { $0.append(value) }
                    return (value, receipt)
                }
            }
            var ordered: [(UInt64, Int)] = []
            for await (value, receipt) in group {
                if case .applied(let ordinal) = receipt { ordered.append((ordinal, value)) }
            }
            return ordered.sorted { $0.0 < $1.0 }
        }
        let log = await dispatcher.inspect { $0 }
        XCTAssertEqual(receipts.map { $0.0 }, (1...16).map { UInt64($0) })
        XCTAssertEqual(log, [0] + receipts.map { $0.1 })
    }

    func testStopWhileDispatchSuspendedDoesNotReplayIntoSuccessor() async throws {
        let (entered, signal) = AsyncStream<Void>.makeStream()
        let (gate, release) = AsyncStream<Void>.makeStream()
        let dispatcher = PlayerOrderedEffectDispatcher(state: [Int](), beforeDispatch: {
            signal.yield(())
            for await _ in gate { break }
        })
        let begun = await dispatcher.begin { $0 = [1] }
        let owner = try XCTUnwrap(begun)
        let old = Task { await dispatcher.submit(owner: owner) { $0.append(99) } }
        var iterator = entered.makeAsyncIterator()
        _ = await iterator.next()
        let stopped = await dispatcher.stop { $0.append(2) }
        XCTAssertTrue(stopped)
        let retired = await old.value
        XCTAssertEqual(retired, .uncertain)
        let unavailable = await dispatcher.submit(owner: owner) { $0.append(100) }
        XCTAssertEqual(unavailable, .unavailable)
        release.finish()
        signal.finish()
        let next = await dispatcher.begin { $0.append(3) }
        let nextOwner = try XCTUnwrap(next)
        let receipt = await dispatcher.submit(owner: nextOwner) { $0.append(4) }
        XCTAssertEqual(receipt, .applied(1))
        let log = await dispatcher.inspect { $0 }
        XCTAssertEqual(log, [1, 2, 3, 4])
    }

    func testReplacementStartsFreshOrdinalAndStopIsNotInput() async throws {
        let dispatcher = PlayerOrderedEffectDispatcher(state: [Int]())
        let other = PlayerOrderedEffectDispatcher(state: [Int]())
        let foreign = await other.begin { $0.append(100) }
        let foreignOwner = try XCTUnwrap(foreign)
        let empty = await dispatcher.submit(owner: foreignOwner) { $0.append(100) }
        XCTAssertEqual(empty, .unavailable)
        let first = await dispatcher.begin { $0.append(1) }
        let firstOwner = try XCTUnwrap(first)
        let one = await dispatcher.submit(owner: firstOwner) { $0.append(2) }
        let second = await dispatcher.begin { $0.append(3) }
        let secondOwner = try XCTUnwrap(second)
        let two = await dispatcher.submit(owner: secondOwner) { $0.append(4) }
        let stopped = await dispatcher.stop { $0.append(5) }
        let duplicateStop = await dispatcher.stop { $0.append(999) }
        let log = await dispatcher.inspect { $0 }
        XCTAssertEqual(one, .applied(1))
        XCTAssertEqual(two, .applied(1))
        XCTAssertTrue(stopped)
        XCTAssertTrue(duplicateStop) // idle fence accepted, no cleanup effect
        XCTAssertEqual(log, [1, 2, 3, 4, 5])
    }

    func testLateProducerCannotAcquireReplacementAuthority() async throws {
        let dispatcher = PlayerOrderedEffectDispatcher(state: [Int]())
        let begun = await dispatcher.begin { $0 = [1] }
        let oldOwner = try XCTUnwrap(begun)
        let (entered, signal) = AsyncStream<Void>.makeStream()
        let (gate, release) = AsyncStream<Void>.makeStream()
        let staleProducer = Task {
            signal.yield(())
            for await _ in gate { break }
            return await dispatcher.submit(owner: oldOwner) { $0.append(99) }
        }
        var iterator = entered.makeAsyncIterator()
        _ = await iterator.next()
        let replacement = await dispatcher.begin { $0.append(2) }
        release.finish()
        signal.finish()
        let staleReceipt = await staleProducer.value
        let currentOwner = try XCTUnwrap(replacement)
        let receipt = await dispatcher.submit(owner: currentOwner) { $0.append(3) }
        let log = await dispatcher.inspect { $0 }
        XCTAssertEqual(staleReceipt, .unavailable)
        XCTAssertEqual(receipt, .applied(1))
        XCTAssertEqual(log, [1, 2, 3])
    }

    func testForeignAndRetiredOwnersNeverConsumeOrdinal() async throws {
        let dispatcher = PlayerOrderedEffectDispatcher(state: [Int]())
        let other = PlayerOrderedEffectDispatcher(state: [Int]())
        let foreign = await other.begin { $0.append(90) }
        let foreignOwner = try XCTUnwrap(foreign)
        let begun = await dispatcher.begin { $0.append(1) }
        let owner = try XCTUnwrap(begun)
        let rejected = await dispatcher.submit(owner: foreignOwner) { $0.append(99) }
        let first = await dispatcher.submit(owner: owner) { $0.append(2) }
        let stopped = await dispatcher.stop { $0.append(3) }
        let retired = await dispatcher.submit(owner: owner) { $0.append(98) }
        let replacement = await dispatcher.begin { $0.append(4) }
        let nextOwner = try XCTUnwrap(replacement)
        let stale = await dispatcher.submit(owner: owner) { $0.append(97) }
        let next = await dispatcher.submit(owner: nextOwner) { $0.append(5) }
        let log = await dispatcher.inspect { $0 }
        XCTAssertEqual(rejected, .unavailable)
        XCTAssertEqual(first, .applied(1))
        XCTAssertTrue(stopped)
        XCTAssertEqual(retired, .unavailable)
        XCTAssertEqual(stale, .unavailable)
        XCTAssertEqual(next, .applied(1))
        XCTAssertEqual(log, [1, 2, 3, 4, 5])
    }
}
