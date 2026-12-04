import Foundation

/// Parses an event stream into frames (spec 11). Feed it chunks split
/// anywhere. An unterminated last event is never returned.
public struct SSEParser: Sendable {
    private var buffer: [UInt8] = []
    private var lastCR = false
    private var event: [UInt8] = []
    private var data: [UInt8] = []
    private var hasData = false
    private var firstLine = true

    public init() {}

    /// Adds text and returns the frames it completes.
    public mutating func push(_ chunk: String) throws -> [Frame] {
        try push(chunk.utf8)
    }

    public mutating func push(_ chunk: some Sequence<UInt8>) throws -> [Frame] {
        var out: [Frame] = []
        for byte in chunk {
            if lastCR {
                lastCR = false
                if byte == UInt8(ascii: "\n") { continue }
            }
            if byte == UInt8(ascii: "\n") || byte == UInt8(ascii: "\r") {
                lastCR = byte == UInt8(ascii: "\r")
                try line(&out)
                buffer.removeAll(keepingCapacity: true)
            } else {
                buffer.append(byte)
                if buffer.count + data.count > Limits.bytes { throw DataError.tooLarge }
            }
        }
        return out
    }

    private mutating func line(_ out: inout [Frame]) throws {
        if firstLine {
            firstLine = false
            if buffer.starts(with: [0xEF, 0xBB, 0xBF]) { buffer.removeFirst(3) }
        }
        if buffer.isEmpty {
            if event.elementsEqual("frame".utf8), !data.isEmpty {
                do {
                    out.append(try decodeJSON(Frame.self, from: Data(data)))
                } catch {
                    throw DataError.badFrame
                }
            }
            event = []
            data = []
            hasData = false
            return
        }
        if buffer[0] == UInt8(ascii: ":") { return }
        let colon = buffer.firstIndex(of: UInt8(ascii: ":"))
        let name = buffer[..<(colon ?? buffer.endIndex)]
        var value = colon.map { buffer[($0 + 1)...] } ?? []
        if value.first == UInt8(ascii: " ") { value = value.dropFirst() }
        if name.elementsEqual("event".utf8) {
            event = Array(value)
        } else if name.elementsEqual("data".utf8) {
            if hasData { data.append(UInt8(ascii: "\n")) }
            data += value
            hasData = true
            if data.count > Limits.bytes { throw DataError.tooLarge }
        }
    }
}

/// What a client does with the HTTP status of a stream request (spec 11).
public enum StreamAnswer: String, Sendable {
    case frames, `static`, gone, retry

    public init(status: Int) {
        self =
            switch status {
            case 200: .frames
            case 204: .static
            case 403, 404, 410: .gone
            default: .retry
            }
    }
}
