import Foundation

/// The answer to an earlier queued submit of the same client (spec 7.3).
public struct OwnAnswer: Codable, Equatable, Sendable {
    public var submit: Submit
    /// The `touches` of the submit's action.
    public var touches: [ID]
    public var outcome: Outcome

    public init(submit: Submit, touches: [ID], outcome: Outcome) {
        self.submit = submit
        self.touches = touches
        self.outcome = outcome
    }
}

/// The block with this id in a frame: in `page.blocks`, `patch.blocks`,
/// `edit.blocks` or the `block` of an `insert` op. A later entry wins, as
/// when the frame is applied.
public func frameBlock(_ frame: Frame?, _ id: ID) -> Block? {
    guard let frame else { return nil }
    func last(_ bs: [Block]?) -> Block? { bs?.last { $0.id == id } }
    if let page = frame.page { return last(page.blocks) }
    if let patch = frame.patch { return last(patch.blocks) }
    if let raw = frame.edit {
        guard let e = try? JSONDecoder().decode(Edit.self, from: JSONEncoder().encode(raw)) else { return nil }
        let inserted = (e.ops ?? []).filter { $0.op == "insert" }.compactMap(\.block)
        return last(e.blocks) ?? last(inserted)
    }
    return nil
}

/// The preconditions of a queued submit just before it is sent (spec 7.3).
/// answers are the own answers received after the read point of the page
/// the submit was made on, in the order received. For each field, the last
/// stored answer on the same path and subject whose `touches` hold the field
/// gives the token, if its frame holds the subject block with one.
/// Otherwise the recorded token stays; a precondition is never dropped.
public func refreshPreconditions(_ s: Submit, _ answers: [OwnAnswer]) -> [ID: String]? {
    guard var out = s.preconditions else { return nil }
    guard let subject = s.subject else { return out }
    for field in out.keys {
        let last = answers.last {
            $0.outcome.outcome == "stored" && $0.submit.path.utf8.elementsEqual(s.path.utf8)
                && $0.submit.subject == subject && $0.touches.contains(field)
        }
        if let token = frameBlock(last?.outcome.frame, subject)?.v?[field] { out[field] = token }
    }
    return out
}
