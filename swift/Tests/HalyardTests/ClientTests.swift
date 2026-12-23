import Foundation
import Network
import Testing

@testable import Halyard

/// A loopback HTTP server that answers each request with what `answer` returns.
final class StubServer: Sendable {
    private let listener: NWListener
    let log = Log()

    final class Log: @unchecked Sendable {
        private let lock = NSLock()
        private var lines: [String] = []
        func add(_ s: String) { lock.withLock { lines.append(s) } }
        var all: [String] { lock.withLock { lines } }
    }

    init(_ answer: @escaping @Sendable (String) -> String) async throws {
        listener = try NWListener(using: .tcp, on: .any)
        let log = log
        listener.newConnectionHandler = { connection in
            connection.start(queue: .global())
            StubServer.read(connection, Data()) { data in
                let request = String(decoding: data, as: UTF8.self)
                log.add(request)
                connection.send(content: Data(answer(request).utf8), isComplete: true,
                    completion: .contentProcessed { _ in connection.cancel() })
            }
        }
        await withCheckedContinuation { (ready: CheckedContinuation<Void, Never>) in
            listener.stateUpdateHandler = { [listener] state in
                if case .ready = state {
                    listener.stateUpdateHandler = nil
                    ready.resume()
                }
            }
            listener.start(queue: .global())
        }
    }

    /// Reads until the headers and a body of Content-Length bytes are in,
    /// since a request can arrive in several segments.
    private static func read(_ c: NWConnection, _ have: Data, _ done: @escaping @Sendable (Data) -> Void) {
        c.receive(minimumIncompleteLength: 1, maximumLength: 65536) { data, _, isComplete, error in
            var all = have
            if let data { all.append(data) }
            if let end = all.range(of: Data("\r\n\r\n".utf8)) {
                let head = String(decoding: all[..<end.lowerBound], as: UTF8.self).lowercased()
                let length = head.split(separator: "\r\n")
                    .first { $0.hasPrefix("content-length:") }
                    .flatMap { Int($0.dropFirst("content-length:".count).trimmingCharacters(in: .whitespaces)) } ?? 0
                if all.count - end.upperBound >= length || isComplete || error != nil { return done(all) }
            } else if isComplete || error != nil {
                return done(all)
            }
            read(c, all, done)
        }
    }

    var url: URL { URL(string: "http://127.0.0.1:\(listener.port!.rawValue)/")! }
    deinit { listener.cancel() }
}

func response(_ status: String, _ body: String = "", headers: [String] = []) -> String {
    (["HTTP/1.1 \(status)", "Connection: close", "Content-Length: \(body.utf8.count)"] + headers)
        .joined(separator: "\r\n") + "\r\n\r\n" + body
}

private actor Frames {
    var all: [Frame] = []
    var opened = 0
    func add(_ f: Frame) { all.append(f) }
    func open() { opened += 1 }
}

private func streamed(_ client: HalyardClient, _ path: String) async throws -> (StreamEnd, [Frame], Int) {
    let seen = Frames()
    let end = try await client.stream(path: path, position: "p 1", onOpen: { await seen.open() },
        onFrame: { await seen.add($0) })
    return (end, await seen.all, await seen.opened)
}

@Test func sendsEncodedQueryCapsAndToken() async throws {
    let server = try await StubServer { _ in response("200 OK", #"{"path":"/b","title":"B","position":"a"}"#) }
    let client = try HalyardClient(base: server.url, caps: ["ui.card@1", "ui.board@1", "ui.card@1"], token: { "tok" })
    #expect(try await client.page("/b c+d&e").title == "B")
    let request = try #require(server.log.all.first)
    let hash = Caps.hash(["ui.board@1", "ui.card@1"])
    #expect(request.hasPrefix("GET /page?path=%2Fb%20c%2Bd%26e&caps=\(escape(hash)) "))
    #expect(request.contains("Authorization: Bearer tok"))
    #expect(request.contains("Origin: \(server.url.absoluteString.dropLast())"))
}

@Test func sendsStartingLanguage() async throws {
    let server = try await StubServer { _ in response("200 OK", #"{"halyard":"2.1","title":"T","nav":[]}"#) }
    _ = try await HalyardClient(base: server.url, lang: "nl-NL").shell()
    #expect(try #require(server.log.all.last).contains("Accept-Language: nl-NL\r\n"))
    for bad in ["nl\r\nX-Evil: 1", "nl\u{2028}", "nl\u{85}", "nl;q=1", "ñl"] {
        _ = try await HalyardClient(base: server.url, lang: bad).shell()
        let sent = try #require(server.log.all.last)
        #expect(!sent.contains("X-Evil") && !sent.contains("Accept-Language: nl;") && !sent.contains("Accept-Language: ñ"))
    }
}

@Test func reportsProblems() async throws {
    let server = try await StubServer { _ in response("404 Not Found", #"{"code":"not_found"}"#) }
    let client = try HalyardClient(base: server.url)
    await #expect(throws: ProblemError(status: 404, problem: Problem(code: "not_found"))) {
        try await client.page("/nope")
    }
    await #expect(throws: ProblemError(status: 404, problem: Problem(code: "not_found"))) {
        try await streamed(client, "/nope")
    }
}

@Test func streamsFramesAndStopsAtGone() async throws {
    let body = ": hb\n\nevent: frame\r\ndata: {\"position\": \"é\", \"reload\": true}\r\n\r\n"
        + "event: frame\ndata: {\"position\": \"p2\", \"gone\": {\"code\": \"forbidden\"}}\n\n"
        + "event: frame\ndata: {\"position\": \"p3\"}\n\n"
    let server = try await StubServer { _ in response("200 OK", body, headers: ["Content-Type: text/event-stream"]) }
    let (end, frames, opened) = try await streamed(HalyardClient(base: server.url), "/b")
    #expect(end == .closed)
    #expect(opened == 1)
    #expect(frames.map(\.position) == ["é", "p2"])
}

@Test func reportsStaticStreams() async throws {
    let server = try await StubServer { _ in response("204 No Content") }
    let (end, frames, opened) = try await streamed(HalyardClient(base: server.url), "/b")
    #expect(end == .static)
    #expect(frames.isEmpty && opened == 0)
}

@Test func refusesRedirectsToAnotherOrigin() async throws {
    let other = try await StubServer { _ in response("200 OK", #"{"title":"Stolen"}"#) }
    let target = other.url.absoluteString
    let server = try await StubServer { _ in response("302 Found", headers: ["Location: \(target)shell"]) }
    let client = try HalyardClient(base: server.url, token: { "tok" })
    await #expect(throws: ProblemError.self) { try await client.shell() }
    #expect(other.log.all.isEmpty)
}

@Test func keepsTheTokenOnSameOriginRedirects() async throws {
    let server = try await StubServer { request in
        request.hasPrefix("GET /shell ")
            ? response("302 Found", headers: ["Location: /moved"])
            : response("200 OK", #"{"halyard":"2.0","title":"T"}"#)
    }
    #expect(try await HalyardClient(base: server.url, token: { "tok" }).shell().title == "T")
    #expect(server.log.all.last?.contains("Authorization: Bearer tok") == true)
}

@Test func refusesPlainHTTP() throws {
    let remote = URL(string: "http://example.test/halyard")!
    #expect(throws: ClientError.insecureBase) { try HalyardClient(base: remote) }
    #expect(throws: Never.self) { try HalyardClient(base: remote, allowInsecure: true) }
    #expect(throws: Never.self) { try HalyardClient(base: URL(string: "http://localhost:1")!) }
    #expect(throws: ClientError.insecureBase) { try HalyardClient(base: URL(string: "file:///tmp")!) }
}

@Test func refusesBodiesOverTheLimit() async throws {
    let big = "[" + String(repeating: "0,", count: Limits.bytes / 2) + "0]"
    let server = try await StubServer { _ in response("200 OK", big) }
    await #expect(throws: DataError.tooLarge) { try await HalyardClient(base: server.url).page("/b") }
}

@Test func refusesStreamEventsOverTheLimit() {
    var parser = SSEParser()
    let line = "data: " + String(repeating: "x", count: Limits.bytes + 1)
    #expect(throws: DataError.tooLarge) { try parser.push("event: frame\n" + line) }
    var split = SSEParser()
    let half = "data: " + String(repeating: "x", count: Limits.bytes / 2 + 1) + "\n"
    #expect(throws: DataError.tooLarge) { try split.push("event: frame\n" + half + half) }
}

/// The worst case within the limits: a page of almost 8 MiB, flat, with one
/// empty markup entry per block. Decoding and resolving must stay fast.
@Test func aLargestPageIsHandledInTime() throws {
    var blocks: [String] = []
    var markup: [String] = []
    var size = 0
    var i = 0
    while size < Limits.bytes - 200 {
        let b = #"{"id":"b\#(i)","type":"halyard.entry@1"},"#
        let m = #"{"id":"m\#(i)","kind":"halyard.section@1","at":"b\#(i)"},"#
        size += b.utf8.count + m.utf8.count
        blocks.append(b)
        markup.append(m)
        i += 1
    }
    let json = #"{"path":"/p","title":"T","position":"1","blocks":[\#(blocks.joined().dropLast())],"markup":[\#(markup.joined().dropLast())]}"#
    #expect(json.utf8.count <= Limits.bytes)
    let start = ContinuousClock.now
    let page = try decodeJSON(Page.self, from: Data(json.utf8))
    let resolver = try Resolver(page)
    let text = try outline(page)
    let elapsed = ContinuousClock.now - start
    #expect(resolver.root.children.count == 2 * i)
    #expect(text.utf8.count < 4 * Limits.bytes)
    #expect(elapsed < .seconds(20), "took \(elapsed) for \(i) blocks")
    print("largest page: \(i) blocks, \(elapsed), outline \(text.utf8.count) bytes")
}

@Test func readsADownloadFileName() {
    #expect(filename(fromDisposition: #"attachment; filename="report.csv""#) == "report.csv")
    #expect(filename(fromDisposition: #"attachment; filename="../../etc/passwd""#) == "passwd")
    #expect(filename(fromDisposition: "attachment; filename=..") == nil)
    #expect(filename(fromDisposition: "attachment") == nil)
    #expect(filename(fromDisposition: nil) == nil)
}

@Test func decodesRegionsAndCoreTwoOne() throws {
    let json = #"{"halyard":"2.1","path":"/a","title":"A","position":"p","regions":[{"id":"nav","type":"halyard-ui.sidebar@1","path":"/s/x/_side"},{"id":7}],"blocks":[],"#
        + #""actions":[{"id":"e","label":"E","scope":{"level":"block"},"submit":true,"many":true}]}"#
    let p = try decodeJSON(Page.self, from: Data(json.utf8))
    #expect(p.regions?.first == Region(id: "nav", type: "halyard-ui.sidebar@1", path: "/s/x/_side"))
    #expect(regionsOf(p, nil).count == 1)
    #expect(p.actions?.first?.many == true)
    let shell = try decodeJSON(Shell.self, from: Data(#"{"halyard":"2.1","title":"T","regions":[]}"#.utf8))
    #expect(shell.regions == [])
    #expect(String(decoding: try JSONEncoder().encode(shell), as: UTF8.self).contains(#""regions":[]"#))
    let none = try decodeJSON(Page.self, from: Data(#"{"halyard":"2.1","path":"/a","title":"A","position":"p"}"#.utf8))
    #expect(none.regions == nil)
}

@Test func uploadsWithTheUploadHeader() async throws {
    let server = try await StubServer { _ in response("200 OK", #"{"id":"u1"}"#) }
    let client = try HalyardClient(base: server.url, caps: ["card@1"], token: { "tok" })
    #expect(try await client.upload(Data("hi".utf8), filename: "a\"b.txt", mimeType: "text/plain") == "u1")
    let request = try #require(server.log.all.first)
    #expect(request.hasPrefix("POST /upload "))
    #expect(request.contains("Halyard-Upload: 1"))
    #expect(request.contains("multipart/form-data; boundary="))
    #expect(multipartName("a\"b\r\n.txt") == "ab.txt")
    #expect(multipartName("\u{0}") == "file")
}

@Test func refusesADownloadOffTheServer() async throws {
    let client = try HalyardClient(base: URL(string: "http://127.0.0.1:1/")!)
    await #expect(throws: URLError.self) { try await client.download("//evil.example/x") }
    await #expect(throws: URLError.self) { try await client.download("https://evil.example/x") }
    for path in ["/../x", "/a/../../x", "/./x", "/%2e%2E/x", "/a/.%2e", "/..\\x", "/a%5C..%5cx", "/..%2f..%2Fx", "/a%2F%2e%2e/x",
        "/../\u{301}x", "/..%2f\u{301}x", "/..\\\u{301}x"] {
        #expect(leavesBase(path), "\(path)")
        await #expect(throws: URLError.self) { try await client.download(path) }
    }
    let marked = ["//\u{301}evil.example", "/\\\u{301}evil.example"]
    for path in marked { #expect(!validPath(path)) }
    let plain = "/\u{301}x/é"
    #expect(validPath(plain) && !leavesBase(plain))
    #expect(!leavesBase("/a%2Fb/a..b/.c/...?q=/../x"))
}

@Test func postsCapsWhenTheServerDoesNotKnowTheToken() async throws {
    let server = try await StubServer { request in
        if request.hasPrefix("POST /caps ") { return response("200 OK", #"{"caps":"s:abc"}"#) }
        if request.contains("caps=s%3Aabc ") { return response("200 OK", #"{"path":"/b","title":"B","position":"a"}"#) }
        return response("409 Conflict", #"{"code":"caps-unknown"}"#)
    }
    let client = try HalyardClient(base: server.url, caps: ["ui.card@1", "edit@1"])
    #expect(try await client.page("/b").title == "B")
    #expect(try await client.page("/b").title == "B")
    let log = server.log.all
    #expect(log.count == 4)
    #expect(log[0].contains("caps=\(escape(Caps.hash(["edit@1", "ui.card@1"]))) "))
    #expect(log[1].hasPrefix("POST /caps ") && log[1].hasSuffix(#"{"caps":["edit@1","ui.card@1"]}"#))
    #expect(log[3].contains("caps=s%3Aabc "))
}
