import Foundation

/// A non-2xx answer from the server.
public struct ProblemError: Error, Equatable, Sendable {
    public let status: Int
    public let problem: Problem

    public init(status: Int, problem: Problem) {
        self.status = status
        self.problem = problem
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

/// Talks to a Halyard server over the HTTP binding (spec 11).
public final class HalyardClient: SessionClient {
    private let base: String
    private let caps: String
    private let token: (@Sendable () async -> String?)?
    private let session: URLSession

    /// - Parameters:
    ///   - base: Base URL of the server.
    ///   - caps: The types the client renders. The baseline is implied.
    ///   - allowInsecure: Allow plain `http` to hosts other than loopback.
    ///   - token: Sent as a bearer token when it returns a value.
    public init(
        base: URL, caps: [String] = [], allowInsecure: Bool = false,
        token: (@Sendable () async -> String?)? = nil
    ) throws {
        let origin = Origin(base)
        let loopback = ["localhost", "127.0.0.1", "::1"].contains(origin.host)
        guard origin.scheme == "https" || (origin.scheme == "http" && (loopback || allowInsecure)) else {
            throw ClientError.insecureBase
        }
        var text = base.absoluteString
        while text.hasSuffix("/") { text.removeLast() }
        self.base = text
        self.caps = Caps.format(caps)
        self.token = token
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
        if !caps.isEmpty, route != "/shell", route != "/catalog", route != "/manifests" {
            query.append(("caps", caps))
        }
        var text = base + route
        if !query.isEmpty { text += "?" + query.map { "\($0)=\(escape($1))" }.joined(separator: "&") }
        guard let url = URL(string: text) else { throw URLError(.badURL) }
        var r = URLRequest(url: url)
        r.setValue(accept, forHTTPHeaderField: "Accept")
        if let body {
            r.httpMethod = "POST"
            r.httpBody = body
            r.setValue("application/json", forHTTPHeaderField: "Content-Type")
        }
        if let t = await token?() { r.setValue("Bearer \(t)", forHTTPHeaderField: "Authorization") }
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

    private func failure(_ status: Int, _ bytes: URLSession.AsyncBytes) async -> ProblemError {
        let problem = try? decodeJSON(Problem.self, from: await read(bytes))
        return ProblemError(status: status, problem: problem ?? Problem(code: "unavailable"))
    }

    private func json<T: Decodable>(_ type: T.Type, _ request: URLRequest) async throws -> T {
        let (bytes, response) = try await session.bytes(for: request)
        let status = (response as? HTTPURLResponse)?.statusCode ?? 0
        guard (200..<300).contains(status) else { throw await failure(status, bytes) }
        return try decodeJSON(type, from: await read(bytes))
    }

    public func shell() async throws -> Shell {
        try await json(Shell.self, request("/shell", [], accept: "application/json"))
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
        try await json(Page.self, request("/page", [("path", path)], accept: "application/json"))
    }

    /// Sends a submit. A refusal is an `Outcome`, not an error.
    public func submit(_ s: Submit) async throws -> Outcome {
        let body = try JSONEncoder().encode(s)
        return try await json(Outcome.self, request("/submit", [], accept: "application/json", body: body))
    }

    public func stream(
        path: String, position: String, onOpen: @escaping @Sendable () async -> Void,
        onFrame: @escaping @Sendable (Frame) async throws -> Void
    ) async throws -> StreamEnd {
        do {
            var r = try await request("/stream", [("path", path), ("position", position)], accept: "text/event-stream")
            // The spec requires no heartbeat, so a quiet stream must not time out.
            r.timeoutInterval = 24 * 60 * 60
            let (bytes, response) = try await session.bytes(for: r)
            defer { bytes.task.cancel() }
            let status = (response as? HTTPURLResponse)?.statusCode ?? 0
            switch StreamAnswer(status: status) {
            case .static: return .static
            case .frames: break
            case .gone, .retry: throw await failure(status, bytes)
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
