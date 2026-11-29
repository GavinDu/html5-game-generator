import XCTest
@testable import GamePlayerCore

final class PlayerHostCommandSequenceTests: XCTestCase {
    func testLaunchAndStopShareOneNonzeroMonotonicDomain() {
        var sequence = PlayerHostCommandSequence()
        XCTAssertEqual(sequence.reserveLaunch(), 1)
        XCTAssertEqual(sequence.reserveStop(), 2)
        XCTAssertEqual(sequence.reserveStop(), 3)
        XCTAssertEqual(sequence.reserveLaunch(), 4)
        XCTAssertEqual(sequence.lastIssued, 4)
    }

    func testRepeatedInterleavingsNeverResetOnStop() {
        var sequence = PlayerHostCommandSequence()
        for index in 1...160 {
            let expected = UInt64(index * 2 - 1)
            XCTAssertEqual(sequence.reserveLaunch(), expected)
            XCTAssertEqual(sequence.reserveStop(), expected + 1)
        }
        XCTAssertEqual(sequence.lastIssued, 320)
    }

    func testLastSequenceReservedForTerminalStop() {
        var sequence = PlayerHostCommandSequence(lastIssued: UInt64.max - 2)
        XCTAssertEqual(sequence.reserveLaunch(), UInt64.max - 1)
        XCTAssertNil(sequence.reserveLaunch())
        XCTAssertEqual(sequence.lastIssued, UInt64.max - 1)
        XCTAssertEqual(sequence.reserveStop(), UInt64.max)
        XCTAssertNil(sequence.reserveLaunch())
        XCTAssertNil(sequence.reserveStop())
        XCTAssertEqual(sequence.lastIssued, UInt64.max)
    }

    func testRepeatedStopAtBoundaryNeverWrapsOrReopensLaunch() {
        var sequence = PlayerHostCommandSequence(lastIssued: UInt64.max - 1)
        XCTAssertNil(sequence.reserveLaunch())
        XCTAssertEqual(sequence.reserveStop(), UInt64.max)
        for _ in 0..<160 {
            XCTAssertNil(sequence.reserveStop())
            XCTAssertNil(sequence.reserveLaunch())
        }
        XCTAssertEqual(sequence.lastIssued, UInt64.max)
    }
}
