import Foundation
import Halyard
import SwiftUI

/// An activated action of a vocabulary kind, as its code sees it (spec 6.1.3).
@MainActor
public struct ActionItem<P> {
    public let props: P
    /// The block, markup or mark id, the page's subject for a page action, or "".
    public let subject: ID
    /// The field key of a field action.
    public let field: ID?
    let show: (String) -> Void
    let fetch: @MainActor (String) async throws -> (data: Data, name: String?)
    /// The client's own texts (spec 10), for the language.
    public let strings: UIStrings

    /// Tells the user what happened, such as what was copied: a short note
    /// over the page, also announced. Text is shown verbatim.
    public func notice(_ text: String) { show(text) }

    /// Fetches path, a path under the server base, with the user's
    /// credentials (spec 6.1.3): the file's bytes and the name the server
    /// sends. It is the only way a kind reaches the server. The kind saves
    /// the file; it never opens it as a page. Paths that break the path
    /// rules of spec 10.1 fail, and so does a client without files.
    public func download(_ path: String) async throws -> (data: Data, name: String?) {
        try await fetch(path)
    }
}

/// What the client gives the code of a vocabulary kind when it runs.
struct KindEnv {
    let strings: UIStrings
    let show: (String) -> Void
    let fetch: @MainActor (String) async throws -> (data: Data, name: String?)
}

/// A registered vocabulary action kind.
struct LocalKind {
    let offers: (Props) -> Bool
    let run: @MainActor (Props, ID, ID?, KindEnv) -> Void
}

extension Renderers {
    /// Runs actions of vocabulary kind P with run, on this client only (spec
    /// 6.1.3). The client calls run only when the user activates the action's
    /// own control, never for a `key` or anything the server sends (6.1.4).
    /// Where run writes the clipboard, it shows what it wrote with
    /// `ActionItem.notice`. offers says whether the client has something to
    /// do for the props; without it, every action whose props decode is
    /// offered.
    public mutating func action<P: ActionProps>(
        _ type: P.Type, offers: @escaping (P) -> Bool = { _ in true }, run: @escaping @MainActor (ActionItem<P>) -> Void
    ) {
        precondition(catalog.kind(P.typeName) == .action, "halyard: \(P.typeName) is not an action kind of a registered vocabulary")
        actions[P.typeName] = LocalKind(
            offers: { P.decode($0).map(offers) ?? false },
            run: { props, subject, field, env in
                guard let p = P.decode(props) else { return }
                run(ActionItem(props: p, subject: subject, field: field, show: env.show, fetch: env.fetch, strings: env.strings))
            })
    }

    /// The actions of page of a kind this client runs, but with nothing to do for their props.
    func idle(_ page: Page) -> Set<ID> {
        Set((page.actions ?? []).filter { a in a.kind.flatMap { actions[$0] }.map { !$0.offers(a.props ?? [:]) } ?? false }.map(\.id))
    }
}

/// Since when each action of a vocabulary kind has its kind and props, so a
/// live update cannot put another effect under a tap (spec 6.1.4).
struct Settled {
    /// How long such an action waits after it appeared or changed.
    static let wait: TimeInterval = 0.5

    private var seen: [ID: (kind: String, props: Props?, at: Date)] = [:]

    /// Notes the actions of page, at time now.
    mutating func note(_ page: Page, now: Date) {
        var next: [ID: (kind: String, props: Props?, at: Date)] = [:]
        for a in page.actions ?? [] {
            guard let kind = a.kind, TypeName(kind) != nil else { continue }
            if let old = seen[a.id], old.kind == kind, old.props == a.props {
                next[a.id] = old
            } else {
                next[a.id] = (kind, a.props, now)
            }
        }
        seen = next
    }

    /// Whether action id has been the same for long enough to run.
    func ready(_ id: ID, now: Date) -> Bool {
        seen[id].map { now.timeIntervalSince($0.at) >= Self.wait } ?? false
    }
}

/// A short note of the client itself, such as what was copied.
struct Note: Equatable {
    let id = UUID()
    let text: String
}

/// Shows the page's note at the bottom for a few seconds, and announces it.
struct NoteOverlay: ViewModifier {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    let context: PageContext

    /// How long a note stays.
    static let stays: Duration = .seconds(5)

    func body(content: Content) -> some View {
        content
            .overlay(alignment: .bottom) {
                if let note = context.note {
                    Text(verbatim: note.text)
                        .font(.callout)
                        .lineLimit(4)
                        .textSelection(.enabled)
                        .padding(.horizontal, 14)
                        .padding(.vertical, 10)
                        .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 12))
                        .shadow(color: .black.opacity(0.15), radius: 6, y: 2)
                        .padding()
                        .transition(.opacity)
                        .id(note.id)
                }
            }
            .animation(reduceMotion ? nil : .default, value: context.note)
            .task(id: context.note?.id) {
                guard let note = context.note else { return }
                AccessibilityNotification.Announcement(note.text).post()
                try? await Task.sleep(for: Self.stays)
                if !Task.isCancelled, context.note?.id == note.id { context.note = nil }
            }
    }
}
