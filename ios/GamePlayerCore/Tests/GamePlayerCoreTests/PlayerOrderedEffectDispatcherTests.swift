import XCTest
@testable import GamePlayerCore

final class PlayerOrderedEffectDispatcherTests: XCTestCase {
    func testActualEffectsFollowReturnedOrdinalsUnderConcurrentAdmission() async {
        let dispatcher = PlayerOrderedEffectDispatcher(state: [Int]())
        let begun = await dispatcher.begin { $0 = [0] }
        XCTAssertTrue(begun)
        let receipts = await withTaskGroup(of: (Int, PlayerOrderedEffectDispatcher<[Int]>.Result).self) { group in
            for value in 1...16 {
                group.addTask {
                    let receipt = await dispatcher.submit { $0.append(value) }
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

    func testStopWhileDispatchSuspendedDoesNotReplayIntoSuccessor() async {
        let (entered, signal) = AsyncStream<Void>.makeStream()
        let (gate, release) = AsyncStream<Void>.makeStream()
        let dispatcher = PlayerOrderedEffectDispatcher(state: [Int](), beforeDispatch: {
            signal.yield(())
            for await _ in gate { break }
        })
        let begun = await dispatcher.begin { $0 = [1] }
        XCTAssertTrue(begun)
        let old = Task { await dispatcher.submit { $0.append(99) } }
        var iterator = entered.makeAsyncIterator()
        _ = await iterator.next()
        let stopped = await dispatcher.stop { $0.append(2) }
        XCTAssertTrue(stopped)
        let retired = await old.value
        XCTAssertEqual(retired, .uncertain)
        let unavailable = await dispatcher.submit { $0.append(100) }
        XCTAssertEqual(unavailable, .unavailable)
        release.finish()
        signal.finish()
        let next = await dispatcher.begin { $0.append(3) }
        XCTAssertTrue(next)
        let receipt = await dispatcher.submit { $0.append(4) }
        XCTAssertEqual(receipt, .applied(1))
        let log = await dispatcher.inspect { $0 }
        XCTAssertEqual(log, [1, 2, 3, 4])
    }

    func testReplacementStartsFreshOrdinalAndStopIsNotInput() async {
        let dispatcher = PlayerOrderedEffectDispatcher(state: [Int]())
        let empty = await dispatcher.submit { $0.append(100) }
        XCTAssertEqual(empty, .unavailable)
        let first = await dispatcher.begin { $0.append(1) }
        let one = await dispatcher.submit { $0.append(2) }
        let second = await dispatcher.begin { $0.append(3) }
        let two = await dispatcher.submit { $0.append(4) }
        let stopped = await dispatcher.stop { $0.append(5) }
        let duplicateStop = await dispatcher.stop { $0.append(999) }
        let log = await dispatcher.inspect { $0 }
        XCTAssertTrue(first)
        XCTAssertTrue(second)
        XCTAssertEqual(one, .applied(1))
        XCTAssertEqual(two, .applied(1))
        XCTAssertTrue(stopped)
        XCTAssertTrue(duplicateStop) // idle fence accepted, no cleanup effect
        XCTAssertEqual(log, [1, 2, 3, 4, 5])
    }
}
