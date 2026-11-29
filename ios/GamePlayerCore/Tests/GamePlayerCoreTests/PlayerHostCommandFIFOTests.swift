import XCTest
@testable import GamePlayerCore

final class PlayerHostCommandFIFOTests: XCTestCase {
    func testCapacityCountsInFlightAndFullDoesNotConsumeOrdinal() throws {
        var queue = PlayerHostCommandFIFO<Int>()
        let limit = PlayerHostCommandFIFO<Int>.capacity
        for i in 1...limit {
            XCTAssertEqual(queue.enqueue(i), .accepted(ordinal: UInt64(i)))
        }
        XCTAssertEqual(queue.outstandingCount, limit)
        let first = try XCTUnwrap(queue.next())
        XCTAssertEqual(first.command, 1)
        XCTAssertEqual(queue.outstandingCount, limit)
        XCTAssertEqual(queue.enqueue(999), .full)
        XCTAssertNil(queue.next())
        XCTAssertEqual(queue.resolve(first.ticket, outcome: .applied), .acknowledged)
        XCTAssertEqual(queue.enqueue(limit + 1), .accepted(ordinal: UInt64(limit + 1)))
        for i in 2...(limit + 1) {
            let item = try XCTUnwrap(queue.next())
            XCTAssertEqual(item.command, i)
            XCTAssertEqual(item.ticket.ordinal, UInt64(i))
            XCTAssertEqual(queue.resolve(item.ticket, outcome: .applied), .acknowledged)
        }
        XCTAssertNil(queue.next())
        XCTAssertEqual(queue.outstandingCount, 0)
    }

    func testForeignAndDuplicateCompletionCannotAdvanceCurrentDispatch() throws {
        var old = PlayerHostCommandFIFO<String>()
        var current = PlayerHostCommandFIFO<String>()
        XCTAssertEqual(old.enqueue("old"), .accepted(ordinal: 1))
        let foreign = try XCTUnwrap(old.next())
        XCTAssertEqual(current.enqueue("one"), .accepted(ordinal: 1))
        XCTAssertEqual(current.enqueue("two"), .accepted(ordinal: 2))
        let first = try XCTUnwrap(current.next())
        XCTAssertEqual(current.resolve(foreign.ticket, outcome: .applied), .stale)
        XCTAssertNil(current.next())
        XCTAssertEqual(current.resolve(first.ticket, outcome: .applied), .acknowledged)
        let second = try XCTUnwrap(current.next())
        XCTAssertEqual(current.resolve(first.ticket, outcome: .unknown), .stale)
        XCTAssertEqual(current.outstandingCount, 1)
        XCTAssertEqual(current.resolve(second.ticket, outcome: .applied), .acknowledged)
        XCTAssertEqual(current.resolve(second.ticket, outcome: .applied), .stale)
        XCTAssertEqual(current.state, .accepting)
    }

    func testUncertainOrRefusedDispatchQuarantinesWithoutRetry() throws {
        for outcome in [PlayerHostCommandFIFO<Int>.Outcome.unknown, .notApplied] {
            var queue = PlayerHostCommandFIFO<Int>()
            XCTAssertEqual(queue.enqueue(1), .accepted(ordinal: 1))
            XCTAssertEqual(queue.enqueue(2), .accepted(ordinal: 2))
            let item = try XCTUnwrap(queue.next())
            XCTAssertEqual(queue.resolve(item.ticket, outcome: outcome), .quarantined)
            XCTAssertEqual(queue.state, .quarantined)
            XCTAssertEqual(queue.outstandingCount, 0)
            XCTAssertNil(queue.next())
            XCTAssertEqual(queue.enqueue(3), .closed)
            XCTAssertEqual(queue.resolve(item.ticket, outcome: .applied), .stale)
            XCTAssertEqual(queue.state, .quarantined)
        }
    }

    func testRetirementClearsLocalWorkAndRejectsLateCompletion() throws {
        var queue = PlayerHostCommandFIFO<Int>()
        XCTAssertEqual(queue.enqueue(1), .accepted(ordinal: 1))
        XCTAssertEqual(queue.enqueue(2), .accepted(ordinal: 2))
        let item = try XCTUnwrap(queue.next())
        queue.retire()
        queue.retire()
        XCTAssertEqual(queue.state, .retired)
        XCTAssertEqual(queue.outstandingCount, 0)
        XCTAssertNil(queue.next())
        XCTAssertEqual(queue.enqueue(3), .closed)
        XCTAssertEqual(queue.resolve(item.ticket, outcome: .applied), .stale)
    }

    func testOrdinalExhaustionNeverWrapsAndAdmittedCommandCanDrain() throws {
        var queue = PlayerHostCommandFIFO<Int>(lastIssued: UInt64.max - 1)
        XCTAssertEqual(queue.enqueue(1), .accepted(ordinal: UInt64.max))
        XCTAssertEqual(queue.enqueue(2), .exhausted)
        let item = try XCTUnwrap(queue.next())
        XCTAssertEqual(item.ticket.ordinal, UInt64.max)
        XCTAssertEqual(queue.resolve(item.ticket, outcome: .applied), .acknowledged)
        XCTAssertEqual(queue.enqueue(3), .exhausted)
        XCTAssertNil(queue.next())
        XCTAssertEqual(queue.outstandingCount, 0)
    }

    func testEmptyQueueAndReplacementAfterRetirement() throws {
        var old = PlayerHostCommandFIFO<Int>()
        XCTAssertNil(old.next())
        XCTAssertEqual(old.enqueue(7), .accepted(ordinal: 1))
        let previous = try XCTUnwrap(old.next())
        old.retire()
        var replacement = PlayerHostCommandFIFO<Int>()
        XCTAssertEqual(replacement.enqueue(8), .accepted(ordinal: 1))
        let next = try XCTUnwrap(replacement.next())
        XCTAssertEqual(replacement.resolve(previous.ticket, outcome: .unknown), .stale)
        XCTAssertEqual(replacement.resolve(next.ticket, outcome: .applied), .acknowledged)
        XCTAssertEqual(replacement.outstandingCount, 0)
    }
}
