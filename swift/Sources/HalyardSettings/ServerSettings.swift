import Foundation
import SwiftUI

/// The app chooses its credential namespace and maps user input to a binding URL.
@MainActor @Observable
public final class ServerSettings {
    public private(set) var server: URL?
    public private(set) var startPath: String?
    private static let key = "server"

    public let keychain: any TokenStore
    let prompt: String
    let endpoint: (URL) -> URL?
    public private(set) var revision = 0

    public init(keychain: any TokenStore, prompt: String = "https://example.com/api/halyard",
                endpoint: @escaping (URL) -> URL? = { $0 }) {
        self.keychain = keychain
        self.prompt = prompt
        self.endpoint = endpoint
        #if DEBUG
        let env = ProcessInfo.processInfo.environment
        if let s = env["HALYARD_URL"], let raw = URL(string: s), allowedServer(raw), let u = endpoint(raw), allowedServer(u) {
            server = u
            startPath = env["HALYARD_PATH"]
            return
        }
        #endif
        if let s = UserDefaults.standard.string(forKey: Self.key), let raw = URL(string: s), allowedServer(raw), let u = endpoint(raw), allowedServer(u) {
            server = u
        }
    }

    /// Sets the server. A new origin starts without a token: the old one stays
    /// in the Keychain under the old origin and is never sent to the new one.
    func set(_ url: URL?) {
        revision += 1
        server = url
        startPath = nil
        UserDefaults.standard.set(url?.absoluteString, forKey: Self.key)
    }
}

/// The server URL and the token for that server.
public struct SettingsView: View {
    public init(settings: ServerSettings) { self.settings = settings }
    private var keychain: any TokenStore { settings.keychain }
    let settings: ServerSettings
    @State private var address = ""
    @State private var token = ""
    @State private var problem: String?
    @State private var loadedFor: Origin?

    public var body: some View {
        Form {
            Section {
                TextField("Server URL", text: $address, prompt: Text(verbatim: settings.prompt))
                    .textContentType(.URL)
                    .autocorrectionDisabled()
                    #if os(iOS)
                    .keyboardType(.URL)
                    .textInputAutocapitalization(.never)
                    #endif
                    .onChange(of: address) { tokenFollowsAddress() }
                SecureField("Token (optional)", text: $token)
                    .textContentType(.password)
            } header: {
                Text("Server")
            } footer: {
                Text("The address must use HTTPS. Plain HTTP works only for this device (localhost). The token is kept in the Keychain for this server only.")
            }
            if let problem {
                Text(verbatim: problem).foregroundStyle(.red)
            }
            Section {
                Button("Connect") { save() }
                    .disabled(address.trimmingCharacters(in: .whitespaces).isEmpty)
                if settings.server != nil {
                    Button("Forget this server", role: .destructive) {
                        if let s = settings.server, !keychain.set(nil, for: Origin(s)) {
                            problem = "The token could not be removed."
                            return
                        }
                        settings.set(nil)
                        address = ""
                        token = ""
                    }
                }
            }
        }
        .formStyle(.grouped)
        .navigationTitle("Server")
        .onAppear {
            address = settings.server?.absoluteString ?? ""
            tokenFollowsAddress()
        }
    }

    /// Shows the stored token of the typed address's origin, and nothing for
    /// another origin, so a token typed for one server is not kept for the next.
    private func tokenFollowsAddress() {
        let origin = URL(string: address.trimmingCharacters(in: .whitespaces)).flatMap { allowedServer($0) ? settings.endpoint($0) : nil }.map(Origin.init)
        guard origin != loadedFor else { return }
        loadedFor = origin
        token = origin.flatMap { keychain.token(for: $0) } ?? ""
    }

    private func save() {
        let text = address.trimmingCharacters(in: .whitespaces)
        guard let raw = URL(string: text), allowedServer(raw), let url = settings.endpoint(raw), allowedServer(url) else {
            problem = "Use an https address, or http://localhost for development."
            return
        }
        problem = nil
        let origin = Origin(url)
        guard loadedFor == origin else {
            tokenFollowsAddress()
            problem = "Confirm the token for this server."
            return
        }
        if !keychain.set(token.isEmpty ? nil : token, for: origin) {
            problem = "The token could not be saved."
            return
        }
        settings.set(url)
    }
}
