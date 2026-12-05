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
    if let raw = frame.edit, let e = try? JSONDecoder().decode(Edit.self, from: JSONEncoder().encode(raw)) {
        let inserted = (e.ops ?? []).filter { $0.op == "insert" }.compactMap(\.block)
        return last(e.blocks) ?? last(inserted)
    }
    return nil
}

/// The preconditions of a queued submit just before it is sent (spec 7.3).
/// `answers` are the own answers received after the read point of the page
/// the submit was made on, in the order received. For each field, the last
/// stored answer on the same path and subject whose `touches` hold the field
/// gives the token, if its frame holds the subject block with one. Otherwise
/// the recorded token stays; a precondition is never dropped.
public func refreshPreconditions(_ s: Submit, _ answers: [OwnAnswer]) -> [ID: String]? {
    guard let pre = s.preconditions else { return nil }
    guard let subject = s.subject else { return pre }
    return refreshSubject(s.path, subject, pre, answers)
}

/// `refreshPreconditions` for each subject of a bulk submit (spec 7.3, rule
/// 10). An earlier answer is on a subject when its `subject` is that block
/// or its `subjects` hold it.
public func refreshSubjectPreconditions(_ s: Submit, _ answers: [OwnAnswer]) -> [ID: [String: String]]? {
    guard let all = s.subjectPreconditions else { return nil }
    var out: [ID: [String: String]] = [:]
    for (id, pre) in all {
        let keyed = Dictionary(uniqueKeysWithValues: pre.map { (ID($0.key), $0.value) })
        out[id] = Dictionary(uniqueKeysWithValues: refreshSubject(s.path, id, keyed, answers).map { ($0.key.string, $0.value) })
    }
    return out
}

private func refreshSubject(_ path: String, _ subject: ID, _ pre: [ID: String], _ answers: [OwnAnswer]) -> [ID: String] {
    var out = pre
    for field in pre.keys {
        let last = answers.last {
            $0.outcome.outcome == "stored" && $0.submit.path == path
                && ($0.submit.subject == subject || ($0.submit.subjects ?? []).contains(subject))
                && $0.touches.contains(field)
        }
        if let token = frameBlock(last?.outcome.frame, subject)?.v?[field] {
            out[field] = token
        }
    }
    return out
}
