import Foundation
import Security

/// The scheme, host and port of a URL: the unit a token belongs to.
public struct Origin: Hashable, Sendable {
    public let scheme: String
    public let host: String
    public let port: Int

    public init(_ url: URL) {
        scheme = url.scheme?.lowercased() ?? ""
        host = url.host?.lowercased() ?? ""
        port = url.port ?? (scheme == "https" ? 443 : 80)
    }

    public var key: String { "\(scheme)://\(host):\(port)" }
}

/// Whether the app may talk to url: `https`, or `http` to a loopback host
/// for development. Other plain-http hosts, such as `.local` names, are
/// refused in every build.
public func allowedServer(_ url: URL) -> Bool {
    let o = Origin(url)
    guard !o.host.isEmpty, url.user == nil, url.password == nil else { return false }
    if o.scheme == "https" { return true }
    return o.scheme == "http" && ["localhost", "127.0.0.1", "::1"].contains(o.host)
}

/// Where bearer tokens are kept, one per server origin.
public protocol TokenStore: Sendable {
    func token(for origin: Origin) -> String?
    /// Replaces the token of origin; nil or empty removes it. False when it could not be saved.
    @discardableResult func set(_ token: String?, for origin: Origin) -> Bool
}

/// The token source for a client of server: it reads the token of that
/// server's origin on every request, so a client never sends the token of
/// another origin, even after the user changes the server.
public func tokenProvider(_ store: any TokenStore, server: URL) -> @Sendable () async -> String? {
    let origin = Origin(server)
    return { store.token(for: origin) }
}

/// Bearer tokens in the Keychain as generic passwords, one per server
/// origin, never synced. On iOS they are readable only while the device is
/// unlocked and never leave this device. On macOS the item is in the login
/// keychain, where that accessibility setting does not apply.
public struct KeychainStore: TokenStore {
    private let service: String

    public init(service: String) { self.service = service }

    public func token(for origin: Origin) -> String? {
        var query = base(origin)
        query[kSecReturnData as String] = true
        query[kSecMatchLimit as String] = kSecMatchLimitOne
        var out: CFTypeRef?
        guard SecItemCopyMatching(query as CFDictionary, &out) == errSecSuccess, let data = out as? Data else { return nil }
        return String(data: data, encoding: .utf8)
    }

    @discardableResult
    public func set(_ token: String?, for origin: Origin) -> Bool {
        let query = base(origin) as CFDictionary
        guard let token, !token.isEmpty else {
            let status = SecItemDelete(query)
            return status == errSecSuccess || status == errSecItemNotFound
        }
        let status = SecItemUpdate(query, [kSecValueData as String: Data(token.utf8)] as CFDictionary)
        guard status == errSecItemNotFound else { return status == errSecSuccess }
        var item = base(origin)
        item[kSecValueData as String] = Data(token.utf8)
        item[kSecAttrAccessible as String] = kSecAttrAccessibleWhenUnlockedThisDeviceOnly
        return SecItemAdd(item as CFDictionary, nil) == errSecSuccess
    }

    private func base(_ origin: Origin) -> [String: Any] {
        [
            kSecClass as String: kSecClassGenericPassword,
            kSecAttrService as String: service,
            kSecAttrAccount as String: origin.key,
            kSecAttrSynchronizable as String: false,
        ]
    }
}
