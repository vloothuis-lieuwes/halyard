import Foundation
import Testing

@testable import HalyardSettings

@Test func onlyHTTPSOrLoopbackHTTPIsAllowed() throws {
    for ok in ["https://demo.example.com/api/halyard", "https://x", "http://localhost:4000", "http://127.0.0.1:4000/api", "http://[::1]:4000"] {
        #expect(allowedServer(try #require(URL(string: ok))), "\(ok)")
    }
    for bad in ["http://example.com", "http://demo.local", "http://rela", "http://127.0.0.2", "https://u:p@x", "https://u@x",
                "ftp://x", "file:///etc/passwd", "javascript:alert(1)", "https://", "/relative"] {
        #expect(!allowedServer(try #require(URL(string: bad))), "\(bad)")
    }
}

@Test func originsIgnoreCaseAndFillTheDefaultPort() throws {
    #expect(Origin(try #require(URL(string: "HTTPS://demo.Example.com/a"))).key == "https://demo.example.com:443")
    #expect(Origin(try #require(URL(string: "https://demo.example.com:443/b"))) == Origin(try #require(URL(string: "https://demo.example.com"))))
    #expect(Origin(try #require(URL(string: "http://localhost/x"))).key == "http://localhost:80")
    #expect(Origin(try #require(URL(string: "https://demo.example.com:8443"))) != Origin(try #require(URL(string: "https://demo.example.com"))))
}

final class MemoryStore: TokenStore, @unchecked Sendable {
    private let lock = NSLock()
    private var tokens: [String: String] = [:]
    func token(for origin: Origin) -> String? { lock.withLock { tokens[origin.key] } }
    func set(_ token: String?, for origin: Origin) -> Bool {
        lock.withLock { tokens[origin.key] = (token ?? "").isEmpty ? nil : token }
        return true
    }
}

@Test func aClientOnlyGetsTheTokenOfItsOwnOrigin() async throws {
    let store = MemoryStore()
    let a = try #require(URL(string: "https://a.example.com/api"))
    let b = try #require(URL(string: "https://b.example.com/api"))
    _ = store.set("secret-a", for: Origin(a))
    let forA = tokenProvider(store, server: a)
    let forB = tokenProvider(store, server: b)
    #expect(await forA() == "secret-a")
    #expect(await forB() == nil)
    // Another port or scheme is another origin.
    #expect(await tokenProvider(store, server: try #require(URL(string: "https://a.example.com:8443/api")))() == nil)
    #expect(await tokenProvider(store, server: try #require(URL(string: "http://a.example.com/api")))() == nil)
    // A token saved for B later never reaches A's client.
    _ = store.set("secret-b", for: Origin(b))
    #expect(await forA() == "secret-a")
    // Clearing A's token stops it at once for A's existing client.
    _ = store.set(nil, for: Origin(a))
    #expect(await forA() == nil)
}
