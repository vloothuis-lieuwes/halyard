import Halyard
import SwiftUI

#if os(iOS)
import Network
import UIKit
#endif

/// Reports intent to open a path, for a prefetch (spec 10.3): a touch that
/// rests for 100 ms without scrolling, or a pointer over the view. A scroll
/// that starts later, or a pointer that leaves, reports leave.
struct PrefetchIntent: ViewModifier {
    let path: () -> String?
    let intent: (String) -> Void
    var leave: (String) -> Void = { _ in }

    func body(content: Content) -> some View {
        hovering(pressing(content))
    }

    @ViewBuilder
    private func pressing(_ content: Content) -> some View {
        #if os(iOS)
        if #available(iOS 18, *) {
            content.gesture(PressIntent(path: path, intent: intent, leave: leave))
        } else {
            content
        }
        #else
        content
        #endif
    }

    private func hovering(_ content: some View) -> some View {
        content.onHover { over in
            if let p = path() { over ? intent(p) : leave(p) }
        }
    }
}

#if os(iOS)
/// A long press of 100 ms that runs beside the tap and the scroll of the
/// view. SwiftUI's own press callbacks miss short taps in a list and fire
/// when a scroll starts on a row.
@available(iOS 18, *)
private struct PressIntent: UIGestureRecognizerRepresentable {
    let path: () -> String?
    let intent: (String) -> Void
    let leave: (String) -> Void

    /// How far a finger moves before the touch is a scroll.
    private static let slop: CGFloat = 10

    final class Coordinator: NSObject, UIGestureRecognizerDelegate {
        var path: String?
        var start = CGPoint.zero

        func gestureRecognizer(_: UIGestureRecognizer,
            shouldRecognizeSimultaneouslyWith _: UIGestureRecognizer) -> Bool { true }

        /// A touch that stops a moving list is not a press.
        func gestureRecognizer(_: UIGestureRecognizer, shouldReceive touch: UITouch) -> Bool {
            var view = touch.view
            while let v = view {
                if (v as? UIScrollView)?.isDecelerating == true { return false }
                view = v.superview
            }
            return true
        }
    }

    func makeCoordinator(converter: CoordinateSpaceConverter) -> Coordinator { Coordinator() }

    func makeUIGestureRecognizer(context: Context) -> UILongPressGestureRecognizer {
        let r = UILongPressGestureRecognizer()
        r.minimumPressDuration = 0.1
        r.allowableMovement = Self.slop
        r.cancelsTouchesInView = false
        r.delaysTouchesEnded = false
        r.delegate = context.coordinator
        return r
    }

    func handleUIGestureRecognizerAction(_ r: UILongPressGestureRecognizer, context: Context) {
        let c = context.coordinator
        let at = r.location(in: nil)
        switch r.state {
        case .began:
            c.start = at
            c.path = path()
            if let p = c.path { intent(p) }
        case .changed, .cancelled:
            // A tap may cancel the recognizer; only movement is leaving.
            guard hypot(at.x - c.start.x, at.y - c.start.y) > Self.slop, let p = c.path else { return }
            c.path = nil
            leave(p)
        default:
            c.path = nil
        }
    }
}

/// The views behind the block rows of one page, to see which are on screen.
@MainActor
final class RowTracker {
    let views = NSHashTable<RowView>.weakObjects()

    final class RowView: UIView {
        var block: ID = ""

        /// The part of the row the user can see, in window coordinates, or nil
        /// when less than half shows: rows under bars or sheets do not count.
        var inView: CGRect? {
            guard let window, bounds.height > 0, bounds.width > 0 else { return nil }
            var top = window.rootViewController
            while let next = top?.presentedViewController { top = next }
            if let cover = top?.view, !isDescendant(of: cover) { return nil }
            let full = convert(bounds, to: window)
            var shown = full.intersection(window.bounds.inset(by: window.safeAreaInsets))
            var view: UIView? = self
            while let v = view {
                if v.isHidden || v.alpha < 0.01 { return nil }
                if let scroll = v as? UIScrollView {
                    shown = shown.intersection(scroll.convert(scroll.bounds.inset(by: scroll.adjustedContentInset), to: window))
                } else if v.clipsToBounds {
                    shown = shown.intersection(v.convert(v.bounds, to: window))
                }
                view = v.superview
            }
            return shown.width * shown.height * 2 >= full.width * full.height ? full : nil
        }

        /// A scroller around the row is touched or moving.
        var scrolling: Bool {
            var view = superview
            while let v = view {
                if let s = v as? UIScrollView, s.isTracking || s.isDragging || s.isDecelerating { return true }
                view = v.superview
            }
            return false
        }
    }
}

private struct RowMarker: UIViewRepresentable {
    let block: ID
    let tracker: RowTracker

    func makeUIView(context _: Context) -> RowTracker.RowView {
        let v = RowTracker.RowView()
        v.isUserInteractionEnabled = false
        return v
    }

    func updateUIView(_ v: RowTracker.RowView, context _: Context) {
        v.block = block
        tracker.views.add(v)
    }
}

/// Whether the network and the battery allow fetching what nobody asked for.
private final class Savings: @unchecked Sendable {
    static let shared = Savings()
    private let monitor = NWPathMonitor()

    private init() { monitor.start(queue: DispatchQueue(label: "halyard.path")) }

    /// False on a metered or low-data network and in low power mode.
    var allowsExtra: Bool {
        let path = monitor.currentPath
        return path.status == .satisfied && !path.isExpensive && !path.isConstrained
            && !ProcessInfo.processInfo.isLowPowerModeEnabled
    }
}
#endif

/// Marks a block row whose being on screen may prefetch its page.
struct VisibleRow: ViewModifier {
    let block: ID
    @Environment(PageContext.self) private var context

    func body(content: Content) -> some View {
        #if os(iOS)
        if #available(iOS 18, *), context.hooks.visible != nil {
            content.background(RowMarker(block: block, tracker: context.rows))
        } else {
            content
        }
        #else
        content
        #endif
    }
}

/// Once scrolling has rested for 300 ms, prefetches the rows in view, in page
/// order (spec 10.3).
struct VisibleScan: ViewModifier {
    let context: PageContext
    @Environment(\.halyardActive) private var active

    func body(content: Content) -> some View {
        #if os(iOS)
        content.task(id: active) {
            guard #available(iOS 18, *), active, let send = context.hooks.visible else { return }
            let savings = Savings.shared
            var last: [ID: CGRect] = [:]
            var since = ContinuousClock.now
            while (try? await Task.sleep(for: .milliseconds(100))) != nil {
                if !context.hooks.visibleLeft() { continue }
                var shown: [ID: CGRect] = [:]
                var moving = false
                for row in context.rows.views.allObjects {
                    guard let rect = row.inView else { continue }
                    shown[row.block] = rect.integral
                    moving = moving || row.scrolling
                }
                if moving || shown != last {
                    last = shown
                    since = .now
                    continue
                }
                guard since.duration(to: .now) >= .milliseconds(300), context.session.held == nil,
                    savings.allowsExtra, let page = context.session.confirmed
                else { continue }
                // The prefetcher takes one at a time and the screen counts them.
                for b in page.blocks where shown[b.id] != nil {
                    if let path = context.visiblePath(b.id) { send(path) }
                }
            }
        }
        #else
        content
        #endif
    }
}
