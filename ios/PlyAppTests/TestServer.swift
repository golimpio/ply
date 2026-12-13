import Foundation
@testable import Ply

/// A server that never answers (port 1), for tests that host screens without a real ply.
@MainActor
enum TestServer {
    static let base = URL(string: "http://127.0.0.1:1")!

    static func info() throws -> ServerInfo {
        try JSONDecoder().decode(ServerInfo.self, from: Data(
            #"{"id":"1","name":"Test","version":"1","authRequired":false,"api":1,"apiMin":1}"#.utf8))
    }

    /// A device registration under `id`, unique per test.
    static func device(_ id: String) -> DeviceContext {
        DeviceContext(id: id,
                      registration: DeviceRegistration(name: "Test", kind: "ios", app: "ply", version: "1"),
                      nextAttempt: { 1 })
    }

    /// The API as that device, over `session` or over the app's own.
    static func api(_ deviceID: String, session: URLSession? = nil) -> APIClient {
        let context = device(deviceID)
        if let session {
            return APIClient(base: base, token: nil, device: context, session: session)
        }
        return APIClient(base: base, token: nil, device: context)
    }

    /// A connection to that server, as the device registered under `deviceID`.
    static func connection(_ deviceID: String, session: URLSession? = nil) throws -> Connection {
        Connection(base: base, info: try info(), api: api(deviceID, session: session))
    }
}
