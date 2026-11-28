import CryptoKit
import XCTest
@testable import GamePlayerCore

private struct StubPackageTransport: GamePackageTransport {
    let data: Data
    func fetchPackage(gameID: String, version: String?) async throws -> Data { data }
}

private struct DelayedPackageTransport: GamePackageTransport {
    let data: Data
    func fetchPackage(gameID: String, version: String?) async throws -> Data {
        if version == "slow" {
            try await Task.sleep(nanoseconds: 2_000_000_000)
        }
        return data
    }
}

private struct StubAssetTransport: GameAssetTransport {
    let responses: [String: Data]
    func fetchAsset(_ asset: PackageAsset) async throws -> Data {
        guard let data = responses[asset.id] else { throw PlayerFailure.network("missing fixture asset") }
        return data
    }
}

private actor StubRuntimeHost: PlayerInputRuntimeHost {
    private(set) var starts = 0
    private(set) var receivedInputs: [PlayerInputEvent] = []
    private(set) var lastAssets: [String: Data] = [:]
    private(set) var paused = false
    private(set) var stopped = false

    func start(package: GamePackageEnvelope, assets: [String: Data]) async throws {
        starts += 1
        lastAssets = assets
    }
    func sendInput(_ event: PlayerInputEvent) async { receivedInputs.append(event) }
    func pause() async { paused = true }
    func resume() async throws { paused = false }
    func stop() async { stopped = true }
}

/// Deterministic suspension barrier: arm before issuing an operation,
/// observe entry, then release it after the competing lifecycle action.
private actor GatedRuntimeHost: PlayerInputRuntimeHost {
    enum Command: Equatable { case start, pause, resume, stop, input }
    private var armed: Command?
    private var blocked: CheckedContinuation<Void, Never>?
    private var entryWaiter: CheckedContinuation<Void, Never>?
    private(set) var pauses = 0
    private var failResumeAfterGate = false

    func arm(_ command: Command, failResume: Bool = false) {
        armed = command
        failResumeAfterGate = failResume
    }
    func waitForEntry() async {
        if blocked != nil { return }
        await withCheckedContinuation { entryWaiter = $0 }
    }
    func release() {
        let continuation = blocked
        blocked = nil
        continuation?.resume()
    }
    private func gate(_ command: Command) async {
        guard armed == command else { return }
        armed = nil
        await withCheckedContinuation { continuation in
            blocked = continuation
            entryWaiter?.resume()
            entryWaiter = nil
        }
    }
    func start(package: GamePackageEnvelope, assets: [String: Data]) async throws { await gate(.start) }
    func pause() async { pauses += 1; await gate(.pause) }
    func resume() async throws {
        let shouldFail = armed == .resume && failResumeAfterGate
        await gate(.resume)
        if shouldFail { throw PlayerFailure.network("fixture resume failure") }
    }
    func stop() async { await gate(.stop) }
    func sendInput(_ event: PlayerInputEvent) async { await gate(.input) }
}

final class PlayerLaunchCoordinatorTests: XCTestCase {
    private func digest(_ ir: String) -> String {
        SHA256.hash(data: Data(ir.utf8)).map { String(format: "%02x", $0) }.joined()
    }

    private func fixturePackage(assetBytes: Data? = nil) -> (Data, [String: Data]) {
        let bytes = assetBytes ?? Data("sprite bytes".utf8)
        let hash = SHA256.hash(data: bytes).map { String(format: "%02x", $0) }.joined()
        let irJSONString = #"{"irVersion":"1.0","nodes":[]}"#
        let irDigest = digest(irJSONString)
        let json = """
        {
          "packageFormatVersion":"2.0",
          "minRuntimeVersion":"2026.10.23.2",
          "irVersion":"1.0",
          "gameId":"game-123",
          "ir":\(irJSONString),
          "assets":[{"id":"sprite","kind":"image","uri":"assets/sprite.png","url":"/v1/games/game-123/assets/sprite","mimeType":"image/png","sha256":"\(hash)"}],
          "irHash":"\(String(irDigest.prefix(12)))",
          "irSha256":"\(irDigest)"
        }
        """
        return (Data(json.utf8), ["sprite": bytes])
    }

    func testLaunchVerifiesAssetBytesBeforeStartingRuntime() async throws {
        let (package, assets) = fixturePackage()
        let runtime = StubRuntimeHost()
        let coordinator = PlayerLaunchCoordinator(
            packageTransport: StubPackageTransport(data: package),
            assetTransport: StubAssetTransport(responses: assets),
            runtime: runtime
        )

        try await coordinator.launch(gameID: "game-123", version: "v7")

        let starts = await runtime.starts
        let loadedAssets = await runtime.lastAssets
        let stage = await coordinator.stage
        XCTAssertEqual(starts, 1)
        XCTAssertEqual(loadedAssets["sprite"], assets["sprite"])
        XCTAssertEqual(stage, .running)
    }

    func testInputIsForwardedOnlyWhileRuntimeIsPlaying() async throws {
        let (package, assets) = fixturePackage()
        let runtime = StubRuntimeHost()
        let coordinator = PlayerLaunchCoordinator(
            packageTransport: StubPackageTransport(data: package),
            assetTransport: StubAssetTransport(responses: assets),
            runtime: runtime
        )
        try await coordinator.launch(gameID: "game-123")

        let move = PlayerInputEvent(action: .moveLeft, phase: .began, source: .touch)
        let deliveredMove = await coordinator.sendInput(move)
        XCTAssertTrue(deliveredMove)
        let firstInputs = await runtime.receivedInputs
        XCTAssertEqual(firstInputs, [move])

        await coordinator.pause()
        let deliveredWhilePaused = await coordinator.sendInput(move)
        XCTAssertFalse(deliveredWhilePaused)
        let pausedInputs = await runtime.receivedInputs
        XCTAssertEqual(pausedInputs, [move])

        try await coordinator.resume()
        let release = PlayerInputEvent(action: .moveLeft, phase: .ended, source: .touch)
        let deliveredRelease = await coordinator.sendInput(release)
        XCTAssertTrue(deliveredRelease)
        let allInputs = await runtime.receivedInputs
        XCTAssertEqual(allInputs, [move, release])
    }

    func testSupersededLaunchCannotOverwriteNewerSessionState() async throws {
        let (package, assets) = fixturePackage()
        let runtime = StubRuntimeHost()
        let coordinator = PlayerLaunchCoordinator(
            packageTransport: DelayedPackageTransport(data: package),
            assetTransport: StubAssetTransport(responses: assets),
            runtime: runtime
        )

        let staleLaunch = Task {
            try await coordinator.launch(gameID: "game-123", version: "slow")
        }
        try await Task.sleep(nanoseconds: 50_000_000)
        try await coordinator.launch(gameID: "game-123", version: "fast")

        do {
            try await staleLaunch.value
            XCTFail("superseded launch should be cancelled")
        } catch {
            XCTAssertEqual(error as? PlayerFailure, .cancelled)
        }

        let starts = await runtime.starts
        let stage = await coordinator.stage
        XCTAssertEqual(starts, 1)
        XCTAssertEqual(stage, .running)
    }

    func testHashMismatchFailsClosedAndDoesNotStartRuntime() async {
        let (package, _) = fixturePackage()
        let runtime = StubRuntimeHost()
        let coordinator = PlayerLaunchCoordinator(
            packageTransport: StubPackageTransport(data: package),
            assetTransport: StubAssetTransport(responses: ["sprite": Data("tampered".utf8)]),
            runtime: runtime
        )

        do {
            try await coordinator.launch(gameID: "game-123")
            XCTFail("tampered asset must not launch")
        } catch let error as PlayerLaunchError {
            XCTAssertEqual(error, .assetHashMismatch("sprite"))
        } catch {
            XCTFail("unexpected error: \(error)")
        }

        let starts = await runtime.starts
        let stage = await coordinator.stage
        XCTAssertEqual(starts, 0)
        XCTAssertEqual(stage, .failed(.malformedPackage))
    }

    func testPrivateAssetWithoutHashFailsClosed() async {
        let bytes = Data("sprite bytes".utf8)
        let irDigest = digest(#"{"irVersion":"1.0"}"#)
        let json = """
        {
          "packageFormatVersion":"2.0",
          "minRuntimeVersion":"2026.10.23.2",
          "irVersion":"1.0",
          "gameId":"game-123",
          "ir":{"irVersion":"1.0"},
          "assets":[{"id":"sprite","kind":"image","uri":"sprite.png","url":"/asset"}],
          "irHash":"\(String(irDigest.prefix(12)))",
          "irSha256":"\(irDigest)"
        }
        """
        let runtime = StubRuntimeHost()
        let coordinator = PlayerLaunchCoordinator(
            packageTransport: StubPackageTransport(data: Data(json.utf8)),
            assetTransport: StubAssetTransport(responses: ["sprite": bytes]),
            runtime: runtime
        )
        do {
            try await coordinator.launch(gameID: "game-123")
            XCTFail("asset without hash must not launch")
        } catch let error as PlayerLaunchError {
            XCTAssertEqual(error, .missingAssetHash("sprite"))
        } catch {
            XCTFail("unexpected error: \(error)")
        }
        let starts = await runtime.starts
        XCTAssertEqual(starts, 0)
    }

    func testSuspendedPauseCannotPublishIntoSuccessorLaunch() async throws {
        let (package, assets) = fixturePackage()
        let runtime = GatedRuntimeHost()
        let coordinator = PlayerLaunchCoordinator(packageTransport: StubPackageTransport(data: package),
            assetTransport: StubAssetTransport(responses: assets), runtime: runtime)
        try await coordinator.launch(gameID: "game-123")
        await runtime.arm(.pause)
        let old = Task { await coordinator.pause() }
        await runtime.waitForEntry()
        await coordinator.pause()
        let pauseCount = await runtime.pauses
        XCTAssertEqual(pauseCount, 1)
        let input = PlayerInputEvent(action: .moveLeft, phase: .began, source: .touch)
        let admitted = await coordinator.sendInput(input)
        XCTAssertFalse(admitted)
        try await coordinator.launch(gameID: "game-123")
        await runtime.release()
        await old.value
        let stage = await coordinator.stage
        XCTAssertEqual(stage, .running)
    }

    func testSuspendedResumeCannotPublishIntoStoppedSession() async throws {
        let (package, assets) = fixturePackage()
        let runtime = GatedRuntimeHost()
        let coordinator = PlayerLaunchCoordinator(packageTransport: StubPackageTransport(data: package),
            assetTransport: StubAssetTransport(responses: assets), runtime: runtime)
        try await coordinator.launch(gameID: "game-123")
        await coordinator.pause()
        await runtime.arm(.resume)
        let old = Task { try await coordinator.resume() }
        await runtime.waitForEntry()
        await coordinator.stop()
        await runtime.release()
        do { try await old.value; XCTFail("superseded resume succeeded") }
        catch { XCTAssertEqual(error as? PlayerFailure, .cancelled) }
        let stage = await coordinator.stage
        XCTAssertEqual(stage, .stopped)
    }

    func testSuspendedStopCannotPublishIntoSuccessorLaunch() async throws {
        let (package, assets) = fixturePackage()
        let runtime = GatedRuntimeHost()
        let coordinator = PlayerLaunchCoordinator(packageTransport: StubPackageTransport(data: package),
            assetTransport: StubAssetTransport(responses: assets), runtime: runtime)
        try await coordinator.launch(gameID: "game-123")
        await runtime.arm(.stop)
        let old = Task { await coordinator.stop() }
        await runtime.waitForEntry()
        let input = PlayerInputEvent(action: .moveLeft, phase: .began, source: .touch)
        let admitted = await coordinator.sendInput(input)
        XCTAssertFalse(admitted)
        try await coordinator.launch(gameID: "game-123")
        await runtime.release()
        await old.value
        let stage = await coordinator.stage
        XCTAssertEqual(stage, .running)
    }

    func testSuspendedInputCannotReportSuccessAcrossPauseResume() async throws {
        let (package, assets) = fixturePackage()
        let runtime = GatedRuntimeHost()
        let coordinator = PlayerLaunchCoordinator(packageTransport: StubPackageTransport(data: package),
            assetTransport: StubAssetTransport(responses: assets), runtime: runtime)
        try await coordinator.launch(gameID: "game-123")
        await runtime.arm(.input)
        let input = PlayerInputEvent(action: .moveLeft, phase: .began, source: .touch)
        let old = Task { await coordinator.sendInput(input) }
        await runtime.waitForEntry()
        await coordinator.pause()
        try await coordinator.resume()
        await runtime.release()
        let admitted = await old.value
        XCTAssertFalse(admitted)
        let stage = await coordinator.stage
        XCTAssertEqual(stage, .running)
    }

    func testSuspendedStartCannotPublishIntoSuccessorLaunch() async throws {
        let (package, assets) = fixturePackage()
        let runtime = GatedRuntimeHost()
        let coordinator = PlayerLaunchCoordinator(packageTransport: StubPackageTransport(data: package),
            assetTransport: StubAssetTransport(responses: assets), runtime: runtime)
        await runtime.arm(.start)
        let old = Task { try await coordinator.launch(gameID: "game-123") }
        await runtime.waitForEntry()
        let starting = await coordinator.stage
        XCTAssertEqual(starting, .startingRuntime)
        try await coordinator.launch(gameID: "game-123")
        await runtime.release()
        do { try await old.value; XCTFail("superseded start succeeded") }
        catch { XCTAssertEqual(error as? PlayerFailure, .cancelled) }
        let stage = await coordinator.stage
        XCTAssertEqual(stage, .running)
    }

    func testSuspendedResumeFailureCannotEscapeAsCurrentSessionError() async throws {
        let (package, assets) = fixturePackage()
        let runtime = GatedRuntimeHost()
        let coordinator = PlayerLaunchCoordinator(packageTransport: StubPackageTransport(data: package),
            assetTransport: StubAssetTransport(responses: assets), runtime: runtime)
        try await coordinator.launch(gameID: "game-123")
        await coordinator.pause()
        await runtime.arm(.resume, failResume: true)
        let old = Task { try await coordinator.resume() }
        await runtime.waitForEntry()
        try await coordinator.launch(gameID: "game-123")
        await runtime.release()
        do { try await old.value; XCTFail("superseded resume succeeded") }
        catch { XCTAssertEqual(error as? PlayerFailure, .cancelled) }
        let stage = await coordinator.stage
        XCTAssertEqual(stage, .running)
    }
}
