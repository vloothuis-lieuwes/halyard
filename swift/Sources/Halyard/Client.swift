import Foundation
import os

/// A non-2xx answer from the server.
public struct ProblemError: Error, Equatable, Sendable {
    public let status: Int
    public let problem: Problem
    /// The Retry-After of the answer, when it had one.
    public let retryAfter: Duration?

    public init(status: Int, problem: Problem, retryAfter: Duration? = nil) {
        self.status = status
        self.problem = problem
        self.retryAfter = retryAfter
    }
}

/// Why a client cannot be built.
public enum ClientError: Error, Equatable {
    /// The base URL is not `https`, or `http` to a loopback host.
    case insecureBase
}

/// How a stream ended without an error.
public enum StreamEnd: Sendable {
    /// The server closed it, a `gone` frame arrived, or the task was cancelled.
    case closed
    /// The page has no live updates; do not reconnect.
    case `static`
}

/// What `PageSession` needs from a client. `HalyardClient` fits.
public protocol SessionClient: Sendable {
    func page(_ path: String) async throws -> Page
    func submit(_ s: Submit) async throws -> Outcome
    /// Calls `onFrame` for each frame of path. `onOpen` runs once the server has accepted the stream.
    func stream(
        path: String, position: String, onOpen: @escaping @Sendable () async -> Void,
        onFrame: @escaping @Sendable (Frame) async throws -> Void
    ) async throws -> StreamEnd
}

private struct Origin: Equatable {
    let scheme: String
    let host: String
    let port: Int

    init(_ url: URL) {
        scheme = url.scheme?.lowercased() ?? ""
        host = url.host?.lowercased() ?? ""
        port = url.port ?? (scheme == "https" ? 443 : 80)
    }
}

/// Refuses redirects to another origin, so the token stays with the server.
private final class SameOrigin: NSObject, URLSessionTaskDelegate {
    func urlSession(
        _ session: URLSession, task: URLSessionTask, willPerformHTTPRedirection response: HTTPURLResponse,
        newRequest request: URLRequest, completionHandler: @escaping @Sendable (URLRequest?) -> Void
    ) {
        guard let from = task.originalRequest?.url, let to = request.url, Origin(from) == Origin(to) else {
            return completionHandler(nil)
        }
        var next = request
        next.setValue(task.originalRequest?.value(forHTTPHeaderField: "Authorization"),
            forHTTPHeaderField: "Authorization")
        completionHandler(next)
    }
}

/// A client that uploads files (spec 11.1) and fetches downloads.
public protocol FileClient: Sendable {
    /// Uploads a file for a `file` input and returns its upload id.
    func upload(_ data: Data, filename: String, mimeType: String) async throws -> String
    /// Fetches a path under the server base with the user's credentials. The
    /// name is the file name the server suggests, if any.
    func download(_ path: String) async throws -> (data: Data, name: String?)
}

/// The Problem code of a caps token the server does not know (spec 11, 18.2.2).
public let capsUnknown = "caps-unknown"

/// A Retry-After header, seconds or an HTTP date, as a wait.
func retryAfter(_ value: String?) -> Duration? {
    guard let value = value?.trimmingCharacters(in: .whitespaces), !value.isEmpty else { return nil }
    // A number too large for Int is still a long wait.
    if value.allSatisfy({ $0.isASCII && $0.isNumber }) {
        let n = Int(value) ?? .max
        return n > 0 ? .seconds(min(n, 86_400)) : nil
    }
    if Int(value) != nil { return nil }
    let f = DateFormatter()
    f.locale = Locale(identifier: "en_US_POSIX")
    f.dateFormat = "EEE, dd MMM yyyy HH:mm:ss zzz"
    // A date that has passed says nothing about how long to wait.
    guard let wait = f.date(from: value)?.timeIntervalSinceNow, wait > 0 else { return nil }
    return .seconds(min(wait, 86_400))
}

/// Listeners for a change of what the user may see.
private final class AccessListeners: @unchecked Sendable {
    private let lock = NSLock()
    private var listeners: [UUID: @Sendable () -> Void] = [:]
    private var sent: String??

    func add(_ fn: @escaping @Sendable () -> Void) -> @Sendable () -> Void {
        let key = UUID()
        lock.withLock { listeners[key] = fn }
        return { [weak self] in
            guard let self else { return }
            lock.withLock { listeners[key] = nil }
        }
    }

    func changed() {
        for fn in lock.withLock({ Array(listeners.values) }) { fn() }
    }

    /// Records the token of a request and reports a change from the one before.
    @discardableResult
    func sending(_ token: String?) -> Bool {
        let differs = lock.withLock {
            defer { sent = .some(token) }
            return sent.map { $0 != token } ?? false
        }
        if differs { changed() }
        return differs
    }
}

/// Talks to a Halyard server over the HTTP binding (spec 11).
public final class HalyardClient: SessionClient, FileClient, PrefetchClient {
    private let base: String
    /// The server's own origin, such as `https://rela.example.com`, sent as `Origin` (see `init`).
    public let origin: String
    /// The caps names, sorted and without duplicates. Empty: baseline only.
    private let capsNames: [String]
    /// The caps token sent now: the caps hash, or one the server returned (spec 18.2.2).
    private let capsToken: OSAllocatedUnfairLock<String>
    private let token: (@Sendable () async -> String?)?
    /// Sent as `Accept-Language` when set (spec 10).
    private let lang: String?
    private let session: URLSession
    private let access = AccessListeners()

    /// Calls fn when what the user may see can have changed: a request
    /// answers 401, or the token differs from the one sent before. Held pages
    /// are then dropped (spec 10.3). Returns a function that removes fn.
    @discardableResult
    public func onAccessChange(_ fn: @escaping @Sendable () -> Void) -> @Sendable () -> Void {
        access.add(fn)
    }

    /// Reads the token now, without sending a request. True when it differs
    /// from the one seen before; the listeners are then told.
    public func accessChanged() async -> Bool {
        access.sending(await token?())
    }

    /// - Parameters:
    ///   - base: Base URL of the server.
    ///   - caps: The types and core caps the client renders. The baseline is
    ///     implied. The client sends their caps hash, and posts the list when
    ///     the server does not know it (spec 18.2.2).
    ///   - allowInsecure: Allow plain `http` to hosts other than loopback.
    ///   - token: Sent as a bearer token when it returns a value.
    ///   - lang: A BCP 47 tag sent as `Accept-Language`, so a server without
    ///     a user setting can choose the shell's `lang` (spec 10). A tag with
    ///     characters other than letters, digits and hyphens is not sent.
    ///     Nil leaves the header to URLSession.
    public init(
        base: URL, caps: [String] = [], allowInsecure: Bool = false,
        token: (@Sendable () async -> String?)? = nil, lang: String? = nil
    ) throws {
        let origin = Origin(base)
        let loopback = ["localhost", "127.0.0.1", "::1"].contains(origin.host)
        guard origin.scheme == "https" || (origin.scheme == "http" && (loopback || allowInsecure)) else {
            throw ClientError.insecureBase
        }
        var text = base.absoluteString
        while text.hasSuffix("/") { text.removeLast() }
        self.base = text
        // A native client is not a web page of another site. It names the
        // server's own origin, as a same-origin page would, so servers that
        // refuse requests without Origin (a CSRF check) accept it.
        let defaultPort = origin.scheme == "https" ? 443 : 80
        self.origin = "\(origin.scheme)://\(origin.host.contains(":") ? "[\(origin.host)]" : origin.host)"
            + (origin.port == defaultPort ? "" : ":\(origin.port)")
        capsNames = Caps.format(caps).split(separator: ",").map(String.init)
        capsToken = OSAllocatedUnfairLock(initialState: Caps.hash(capsNames))
        self.token = token
        self.lang = lang.flatMap { tag in
            !tag.isEmpty && tag.unicodeScalars.allSatisfy { $0.isASCII && ($0 == "-" || CharacterSet.alphanumerics.contains($0)) }
                ? tag : nil
        }
        let config = URLSessionConfiguration.ephemeral
        config.urlCache = nil
        config.httpCookieStorage = nil
        config.httpShouldSetCookies = false
        config.urlCredentialStorage = nil
        session = URLSession(configuration: config, delegate: SameOrigin(), delegateQueue: nil)
    }

    deinit { session.finishTasksAndInvalidate() }

    private func request(_ route: String, _ query: [(String, String)], accept: String, body: Data? = nil)
        async throws -> URLRequest
    {
        var query = query
        if !capsNames.isEmpty, ["/shell", "/page", "/submit", "/stream"].contains(route) {
            query.append(("caps", capsToken.withLock { $0 }))
        }
        var text = base + route
        if !query.isEmpty { text += "?" + query.map { "\($0)=\(escape($1))" }.joined(separator: "&") }
        guard let url = URL(string: text) else { throw URLError(.badURL) }
        var r = URLRequest(url: url)
        r.setValue(accept, forHTTPHeaderField: "Accept")
        r.setValue(origin, forHTTPHeaderField: "Origin")
        if let lang { r.setValue(lang, forHTTPHeaderField: "Accept-Language") }
        if let body {
            r.httpMethod = "POST"
            r.httpBody = body
            r.setValue("application/json", forHTTPHeaderField: "Content-Type")
        }
        let t = await token?()
        access.sending(t)
        if let t { r.setValue("Bearer \(t)", forHTTPHeaderField: "Authorization") }
        return r
    }

    private func read(_ bytes: URLSession.AsyncBytes) async throws -> Data {
        var data = Data()
        for try await byte in bytes {
            data.append(byte)
            if data.count > Limits.bytes { throw DataError.tooLarge }
        }
        return data
    }

    private func failure(_ response: URLResponse, _ bytes: URLSession.AsyncBytes) async -> ProblemError {
        let http = response as? HTTPURLResponse
        let status = http?.statusCode ?? 0
        if status == 401 { access.changed() }
        let problem = try? decodeJSON(Problem.self, from: await read(bytes))
        return ProblemError(status: status, problem: problem ?? Problem(code: "unavailable"),
            retryAfter: retryAfter(http?.value(forHTTPHeaderField: "Retry-After")))
    }

    private func json<T: Decodable>(_ type: T.Type, _ request: URLRequest) async throws -> T {
        let (bytes, response) = try await session.bytes(for: request)
        let status = (response as? HTTPURLResponse)?.statusCode ?? 0
        guard (200..<300).contains(status) else { throw await failure(response, bytes) }
        return try decodeJSON(type, from: await read(bytes))
    }

    /// Runs send; when the server does not know the caps token, posts the
    /// caps list and runs send once more with the new token (spec 18.2.2).
    /// The server refuses before it acts, so a retried submit is safe.
    private func withCaps<T>(_ send: () async throws -> T) async throws -> T {
        do {
            return try await send()
        } catch let e as ProblemError where e.status == 409 && e.problem.code == capsUnknown && !capsNames.isEmpty {
            try await postCaps()
            return try await send()
        }
    }

    /// Posts the caps list and keeps the token the server answers.
    private func postCaps() async throws {
        struct Body: Encodable { let caps: [String] }
        struct Answer: Decodable { let caps: String }
        let body = try JSONEncoder().encode(Body(caps: capsNames))
        let answer = try await json(Answer.self, request("/caps", [], accept: "application/json", body: body))
        guard Caps.isToken(answer.caps) else { throw DataError.badCapsToken }
        capsToken.withLock { $0 = answer.caps }
    }

    public func shell() async throws -> Shell {
        try await withCaps { try await json(Shell.self, request("/shell", [], accept: "application/json")) }
    }

    /// Every type the server knows (spec 18.1).
    public func catalog() async throws -> [TypeRef] {
        struct Answer: Decodable { let types: [TypeRef] }
        return try await json(Answer.self, request("/catalog", [], accept: "application/json")).types
    }

    /// The manifests the server uses, the baseline first.
    public func manifests() async throws -> [Manifest] {
        struct Answer: Decodable { let manifests: [Manifest] }
        return try await json(Answer.self, request("/manifests", [], accept: "application/json")).manifests
    }

    public func page(_ path: String) async throws -> Page {
        try await withCaps { try await json(Page.self, request("/page", [("path", path)], accept: "application/json")) }
    }

    /// Fetches a page the user has not chosen yet, marked with
    /// `prefetch=<level>` (spec 10.3). Fetch only a path of
    /// `Resolver.prefetchPaths`, at its level or at `intent`.
    public func prefetch(_ path: String, level: PrefetchLevel) async throws -> Page {
        try await json(Page.self,
            request("/page", [("path", path), ("prefetch", level.rawValue)], accept: "application/json"))
    }

    /// Sends a submit. A refusal is an `Outcome`, not an error.
    public func submit(_ s: Submit) async throws -> Outcome {
        let body = try JSONEncoder().encode(s)
        return try await withCaps {
            try await json(Outcome.self, request("/submit", [], accept: "application/json", body: body))
        }
    }

    public func upload(_ data: Data, filename: String, mimeType: String) async throws -> String {
        struct Answer: Decodable { let id: String }
        let boundary = "halyard-" + UUID().uuidString
        let safeName = multipartName(filename)
        let safeType = mimeType.contains(where: { $0.isNewline }) ? "application/octet-stream" : mimeType
        var body = Data()
        body.append(Data("--\(boundary)\r\n".utf8))
        body.append(Data("Content-Disposition: form-data; name=\"file\"; filename=\"\(safeName)\"\r\n".utf8))
        body.append(Data("Content-Type: \(safeType)\r\n\r\n".utf8))
        body.append(data)
        body.append(Data("\r\n--\(boundary)--\r\n".utf8))
        var r = try await request("/upload", [], accept: "application/json", body: body)
        r.setValue("multipart/form-data; boundary=\(boundary)", forHTTPHeaderField: "Content-Type")
        r.setValue("1", forHTTPHeaderField: "Halyard-Upload")
        return try await json(Answer.self, r).id
    }

    /// Fetches path relative to the base. It must pass the path rules of
    /// spec 10.1 and stay under the base (6.1.3).
    public func download(_ path: String) async throws -> (data: Data, name: String?) {
        guard validPath(path), !path.utf8.contains(UInt8(ascii: "#")), !leavesBase(path), let url = URL(string: base + path) else {
            throw URLError(.badURL)
        }
        var r = URLRequest(url: url)
        r.setValue(origin, forHTTPHeaderField: "Origin")
        if let t = await token?() { r.setValue("Bearer \(t)", forHTTPHeaderField: "Authorization") }
        let (bytes, response) = try await session.bytes(for: r)
        let http = response as? HTTPURLResponse
        let status = http?.statusCode ?? 0
        guard (200..<300).contains(status) else { throw await failure(response, bytes) }
        let data = try await read(bytes)
        return (data, http.flatMap { filename(fromDisposition: $0.value(forHTTPHeaderField: "Content-Disposition")) })
    }

    public func stream(
        path: String, position: String, onOpen: @escaping @Sendable () async -> Void,
        onFrame: @escaping @Sendable (Frame) async throws -> Void
    ) async throws -> StreamEnd {
        do {
            let (bytes, response) = try await withCaps {
                var r = try await request("/stream", [("path", path), ("position", position)], accept: "text/event-stream")
                // The spec requires no heartbeat, so a quiet stream must not time out.
                r.timeoutInterval = 24 * 60 * 60
                let (bytes, response) = try await session.bytes(for: r)
                if (response as? HTTPURLResponse)?.statusCode == 409 {
                    defer { bytes.task.cancel() }
                    throw await failure(response, bytes)
                }
                return (bytes, response)
            }
            let status = (response as? HTTPURLResponse)?.statusCode ?? 0
            defer { bytes.task.cancel() }
            switch StreamAnswer(status: status) {
            case .static: return .static
            case .frames: break
            case .gone, .retry: throw await failure(response, bytes)
            }
            await onOpen()
            var parser = SSEParser()
            var line: [UInt8] = []
            for try await byte in bytes {
                line.append(byte)
                if byte != UInt8(ascii: "\n"), byte != UInt8(ascii: "\r"), line.count < 65536 { continue }
                for frame in try parser.push(line) {
                    try await onFrame(frame)
                    if frame.gone != nil { return .closed }
                }
                line.removeAll(keepingCapacity: true)
            }
            return .closed
        } catch {
            if Task.isCancelled { return .closed }
            throw error
        }
    }
}

/// The file name of a Content-Disposition header, without any directory part.
func filename(fromDisposition header: String?) -> String? {
    guard let header else { return nil }
    for part in header.split(separator: ";") {
        let kv = part.trimmingCharacters(in: .whitespaces)
        guard kv.lowercased().hasPrefix("filename=") else { continue }
        var name = String(kv.dropFirst("filename=".count))
        if name.hasPrefix("\""), name.hasSuffix("\""), name.count >= 2 { name = String(name.dropFirst().dropLast()) }
        name = name.split(whereSeparator: { $0 == "/" || $0 == "\\" }).last.map(String.init) ?? ""
        name = String(name.unicodeScalars.filter { $0.value >= 0x20 && $0.value != 0x7f }.map(Character.init))
        if name.isEmpty || name == "." || name == ".." { return nil }
        return name
    }
    return nil
}

/// name without control characters, quotes and backslashes, safe in a multipart header.
func multipartName(_ name: String) -> String {
    let kept = name.unicodeScalars.filter { $0.value >= 0x20 && $0.value != 0x7f && $0 != "\"" && $0 != "\\" }
    let out = String(String.UnicodeScalarView(kept))
    return out.isEmpty ? "file" : out
}
