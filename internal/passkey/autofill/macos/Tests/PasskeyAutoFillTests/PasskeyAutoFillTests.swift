import Foundation
import XCTest
@testable import PasskeyAutoFill

private final class FakeHost: PasskeyAutoFillHost, @unchecked Sendable {
    var identities: [PasskeyIdentity] = []
    var listRPIDs: [String] = []
    var assertRequests: [PasskeyAssertionRequest] = []
    var registerRequests: [PasskeyRegistrationRequest] = []
    var assertError: PasskeyAutoFillError?
    var registerError: PasskeyAutoFillError?

    func listIdentities(rpID: String) async throws -> [PasskeyIdentity] {
        listRPIDs.append(rpID)
        return identities
    }

    func register(_ request: PasskeyRegistrationRequest) async throws -> PasskeyRegistrationResponse {
        registerRequests.append(request)
        if let registerError { throw registerError }
        return PasskeyRegistrationResponse(
            rpID: request.rpID,
            clientDataHash: request.clientDataHash,
            credentialID: Data([1, 2, 3, 4]),
            attestationObject: Data([5, 6])
        )
    }

    func assert(_ request: PasskeyAssertionRequest) async throws -> PasskeyAssertionResponse {
        assertRequests.append(request)
        if let assertError { throw assertError }
        return PasskeyAssertionResponse(
            rpID: request.rpID,
            credentialID: request.credentialID ?? Data([1]),
            userHandle: request.userHandle ?? Data([9]),
            authenticatorData: Data([7, 8]),
            signature: Data([10, 11])
        )
    }

    func assertWithoutUI(_ request: PasskeyAssertionRequest) async throws -> PasskeyAssertionResponse {
        try await assert(request)
    }
}

final class PasskeyAutoFillServiceTests: XCTestCase {
    func testListFiltersForeignRelyingParty() async throws {
        let host = FakeHost()
        host.identities = [
            PasskeyIdentity(cipherID: "c1", cipherName: "Example", userName: "avery",
                            credentialID: Data([1]), rpID: "example.com"),
            PasskeyIdentity(cipherID: "c2", cipherName: "Other", userName: "avery",
                            credentialID: Data([2]), rpID: "other.example.org"),
        ]
        let service = PasskeyAutoFillService(host: host)
        let list = try await service.listIdentities(rpID: "EXAMPLE.COM")
        XCTAssertEqual(list.map(\.cipherID), ["c1"])
        XCTAssertEqual(host.listRPIDs, ["EXAMPLE.COM"])
    }

    func testSilentAssertionRefusesRequiredVerification() async throws {
        let host = FakeHost()
        let service = PasskeyAutoFillService(host: host)
        let request = PasskeyAssertionRequest(
            rpID: "example.com", clientDataHash: Data(repeating: 0, count: 32),
            userVerification: .required, allowCredentials: [Data([1])], credentialID: Data([1])
        )
        do {
            _ = try await service.assertWithoutUserInterface(request)
            XCTFail("required UV must require interaction")
        } catch let error as PasskeyAutoFillError {
            XCTAssertEqual(error, .userInteractionRequired)
        }
        XCTAssertTrue(host.assertRequests.isEmpty)
    }

    func testAssertionRejectsCredentialOutsideAllowList() async throws {
        let host = FakeHost()
        let service = PasskeyAutoFillService(host: host)
        let request = PasskeyAssertionRequest(
            rpID: "example.com", clientDataHash: Data(repeating: 0, count: 32),
            allowCredentials: [Data([1])], credentialID: Data([2])
        )
        do {
            _ = try await service.assert(request)
            XCTFail("credential outside allow list must be refused")
        } catch let error as PasskeyAutoFillError {
            XCTAssertEqual(error, .credentialNotFound)
        }
        XCTAssertTrue(host.assertRequests.isEmpty)
    }

    func testAssertionRejectsBadClientDataHash() async throws {
        let host = FakeHost()
        let service = PasskeyAutoFillService(host: host)
        let request = PasskeyAssertionRequest(rpID: "example.com", clientDataHash: Data([1, 2]))
        do {
            _ = try await service.assert(request)
            XCTFail("short client data hash must be refused")
        } catch let error as PasskeyAutoFillError {
            XCTAssertEqual(error, .invalidRequest)
        }
    }

    func testRegistrationValidatesRequestAndForwards() async throws {
        let host = FakeHost()
        let service = PasskeyAutoFillService(host: host)
        let bad = PasskeyRegistrationRequest(
            rpID: "example.com", clientDataHash: Data([1, 2]),
            cipherID: "c1", userName: "avery", userHandle: Data([1])
        )
        do {
            _ = try await service.register(bad)
            XCTFail("short client data hash must be refused")
        } catch let error as PasskeyAutoFillError {
            XCTAssertEqual(error, .invalidRequest)
        }
        let good = PasskeyRegistrationRequest(
            rpID: "example.com", clientDataHash: Data(repeating: 0, count: 32),
            cipherID: "", userName: "avery", userHandle: Data([1]),
            supportedAlgorithms: [-7], excludedCredentials: [Data([3])],
            userVerification: .required
        )
        let response = try await service.register(good)
        XCTAssertEqual(response.rpID, "example.com")
        XCTAssertEqual(host.registerRequests, [good])
    }

    func testHostErrorsPropagate() async throws {
        let host = FakeHost()
        host.assertError = .userInteractionRequired
        let service = PasskeyAutoFillService(host: host)
        let request = PasskeyAssertionRequest(
            rpID: "example.com", clientDataHash: Data(repeating: 0, count: 32),
            credentialID: Data([1])
        )
        do {
            _ = try await service.assert(request)
            XCTFail("host error must propagate")
        } catch let error as PasskeyAutoFillError {
            XCTAssertEqual(error, .userInteractionRequired)
        }
        host.registerError = .excludedCredential
        let registration = PasskeyRegistrationRequest(
            rpID: "example.com", clientDataHash: Data(repeating: 0, count: 32),
            cipherID: "c1", userName: "avery", userHandle: Data([1])
        )
        do {
            _ = try await service.register(registration)
            XCTFail("host registration error must propagate")
        } catch let error as PasskeyAutoFillError {
            XCTAssertEqual(error, .excludedCredential)
        }
    }

    func testXPCListenerPinsExtensionCodeSigningRequirement() {
        let requirement = PasskeyAutoFillXPCListener.defaultCodeSigningRequirement
        XCTAssertTrue(requirement.contains("anchor apple generic"))
        XCTAssertTrue(requirement.contains("identifier \"\(PasskeyAutoFillXPCListener.defaultExtensionBundleID)\""))
        let listener = PasskeyAutoFillXPCListener { _, _ in Data() }
        XCTAssertNotNil(listener)
    }

    func testErrorCodeMappingFromGo() {
        XCTAssertEqual(PasskeyAutoFillError.from(code: "userCanceled"), .userCanceled)
        XCTAssertEqual(PasskeyAutoFillError.from(code: "userInteractionRequired"), .userInteractionRequired)
        XCTAssertEqual(PasskeyAutoFillError.from(code: "credentialIdentityNotFound"), .credentialNotFound)
        XCTAssertEqual(PasskeyAutoFillError.from(code: "matchedExcludedCredential"), .excludedCredential)
        XCTAssertEqual(PasskeyAutoFillError.from(code: "notSupported"), .notSupported)
        XCTAssertEqual(PasskeyAutoFillError.from(code: "anything-else"), .failed)
    }
}
