import Halyard
import SwiftUI

#if canImport(AppKit)
import AppKit
#elseif canImport(UIKit)
import UIKit
#endif

// Review capture (spec/review-capture.md): in a debug build with
// HALYARD_REVIEW_DIR set, the reviewer points at a block and saves a record
// of it with a note. Release builds keep only a modifier that does nothing.

extension View {
    /// Tags this view as drawing item id of the page, a block or markup, so
    /// a review capture (spec/review-capture.md) that picks a point in it
    /// names the item. The host's block views and markup headers are
    /// tagged already; a lens tags the views it draws for a block itself.
    /// The smallest tagged view under the point wins. Outside a debug
    /// build with `HALYARD_REVIEW_DIR` set it does nothing.
    public func reviewTarget(_ id: ID) -> some View {
        #if DEBUG
        modifier(ReviewTag(id: id))
        #else
        self
        #endif
    }
}

#if DEBUG

/// The record of one capture: format `halyard.review@1`.
struct ReviewRecord: Encodable {
    var format = "halyard.review@1"
    var time: String
    var note = ""
    var client: Client
    var page: PageInfo?
    var target: Target
    var ancestors: [Ref] = []
    var rect: Rect?

    struct Client: Encodable {
        var name = "halyard-swift"
        var version: String?
        var app: String?
        var platform: String
        var window: Window
        var appearance: String?
        var lang: String?
    }

    struct Window: Encodable {
        var width: Double
        var height: Double
        var scale: Double
    }

    struct PageInfo: Encodable {
        var path: String
        var title: String
        var position: String
        var halyard: String
        var lens: String?
    }

    struct Target: Encodable {
        var kind: String
        var id: ID?
        var block: Block?
        var markup: Markup?
        var actions: [Action]?
    }

    struct Ref: Encodable, Equatable {
        var kind = "markup"
        var id: ID
        var type: String
        var label: String?
    }

    struct Rect: Encodable, Equatable {
        var x: Int
        var y: Int
        var width: Int
        var height: Int
        var unit = "px"
    }
}

enum Review {
    /// The folder captures go to, or nil when capture is off.
    static let folder: URL? = {
        guard let path = ProcessInfo.processInfo.environment["HALYARD_REVIEW_DIR"], !path.isEmpty else { return nil }
        return URL(fileURLWithPath: (path as NSString).expandingTildeInPath, isDirectory: true)
    }()

    static var enabled: Bool { folder != nil }

    /// The Darwin notification that toggles inspect mode.
    static let toggleNotification = "dev.halyard.review.toggle"

    /// The target and ancestors of item id on page, with the actions the
    /// page offers on it. Nil id is the page itself.
    static func target(_ id: ID?, page: Page?, resolver: Resolver?, actions: (ID?) -> [Action])
        -> (ReviewRecord.Target, [ReviewRecord.Ref])
    {
        guard let id else { return (.init(kind: "page", actions: actions(nil)), []) }
        let refs = resolver.map { ancestors(of: id, in: $0.root) } ?? []
        if let b = page?.blocks.first(where: { $0.id == id }) {
            return (.init(kind: "block", id: id, block: b, actions: actions(id)), refs)
        }
        if let m = page?.markup?.first(where: { $0.id == id }) {
            return (.init(kind: "markup", id: id, markup: m, actions: actions(id)), refs)
        }
        return (.init(kind: "unknown", id: id), [])
    }

    /// The markup that holds id in the tree under node, outermost first.
    static func ancestors(of id: ID, in node: TreeNode) -> [ReviewRecord.Ref] {
        func walk(_ n: TreeNode, _ path: [ReviewRecord.Ref]) -> [ReviewRecord.Ref]? {
            if n.block?.id == id || n.markup?.id == id { return path }
            var path = path
            if let m = n.markup { path.append(.init(id: m.id, type: m.kind, label: m.label)) }
            for c in n.children {
                if let found = walk(c, path) { return found }
            }
            return nil
        }
        return walk(node, []) ?? []
    }

    /// Among tagged rects that hold point, the index of the smallest: the
    /// nearest tagged view. Untagged rects (the page) lose to tagged ones.
    static func hit(_ point: CGPoint, _ rects: [(rect: CGRect, tagged: Bool)]) -> Int? {
        var best: Int?
        for (i, r) in rects.enumerated() where r.rect.contains(point) {
            guard let b = best else {
                best = i
                continue
            }
            let (x, y) = (rects[b], r)
            if y.tagged != x.tagged ? y.tagged : y.rect.width * y.rect.height < x.rect.width * x.rect.height {
                best = i
            }
        }
        return best
    }

    /// The pixel rect of a point rect in an image of size points at scale,
    /// clamped to the image.
    static func pixels(_ rect: CGRect, scale: CGFloat, in size: CGSize) -> ReviewRecord.Rect {
        let r = CGRect(x: rect.minX * scale, y: rect.minY * scale, width: rect.width * scale,
            height: rect.height * scale).integral
            .intersection(CGRect(x: 0, y: 0, width: size.width * scale, height: size.height * scale).integral)
        guard !r.isNull else { return .init(x: 0, y: 0, width: 0, height: 0) }
        return .init(x: Int(r.minX), y: Int(r.minY), width: Int(r.width), height: Int(r.height))
    }

    static func timeString(_ at: Date) -> String {
        let f = DateFormatter()
        f.locale = Locale(identifier: "en_US_POSIX")
        f.timeZone = TimeZone(identifier: "UTC")
        f.dateFormat = "yyyy-MM-dd'T'HH:mm:ss.SSS'Z'"
        return f.string(from: at)
    }

    /// Writes files to a new folder in dir named by the UTC time at, with a
    /// counter when the name is taken, readable by the user only. dir gets
    /// a .gitignore that ignores everything.
    static func write(_ files: [String: Data], at: Date, in dir: URL) throws -> URL {
        let fm = FileManager.default
        try fm.createDirectory(at: dir, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        let ignore = dir.appendingPathComponent(".gitignore")
        if !fm.fileExists(atPath: ignore.path) {
            try Data("*\n".utf8).write(to: ignore)
        }
        let f = DateFormatter()
        f.locale = Locale(identifier: "en_US_POSIX")
        f.timeZone = TimeZone(identifier: "UTC")
        f.dateFormat = "yyyyMMdd'T'HHmmss.SSS'Z'"
        let name = f.string(from: at)
        var n = 1
        var out: URL
        while true {
            out = dir.appendingPathComponent(n == 1 ? name : "\(name)-\(n)", isDirectory: true)
            do {
                // Fails when the folder exists, so two captures never share one.
                try fm.createDirectory(at: out, withIntermediateDirectories: false,
                    attributes: [.posixPermissions: 0o700])
                break
            } catch CocoaError.fileWriteFileExists where n < 1000 {
                n += 1
            }
        }
        for (file, data) in files {
            let url = out.appendingPathComponent(file)
            guard fm.createFile(atPath: url.path, contents: data, attributes: [.posixPermissions: 0o600]) else {
                throw CocoaError(.fileWriteUnknown)
            }
        }
        return out
    }

    static func json(_ record: ReviewRecord) throws -> Data {
        let e = JSONEncoder()
        e.outputFormatting = [.prettyPrinted, .sortedKeys, .withoutEscapingSlashes]
        return try e.encode(record) + Data("\n".utf8)
    }

    static var appVersion: (version: String?, app: String?) {
        let info = Bundle.main.infoDictionary ?? [:]
        let short = info["CFBundleShortVersionString"] as? String
        let build = info["CFBundleVersion"] as? String
        let version = [short, build.map { "(\($0))" }].compactMap { $0 }.joined(separator: " ")
        return (version.isEmpty ? nil : version, Bundle.main.bundleIdentifier)
    }

    static var platform: String {
        let v = ProcessInfo.processInfo.operatingSystemVersion
        let version = "\(v.majorVersion).\(v.minorVersion).\(v.patchVersion)"
        #if os(macOS)
        return "macOS \(version)"
        #elseif targetEnvironment(simulator)
        return "iOS \(version) Simulator, \(ProcessInfo.processInfo.environment["SIMULATOR_MODEL_IDENTIFIER"] ?? "")"
        #else
        return "iOS \(version)"
        #endif
    }
}

/// Puts a probe behind the tagged view.
struct ReviewTag: ViewModifier {
    let id: ID?
    var page: PageContext?
    @Environment(PageContext.self) private var context: PageContext?

    func body(content: Content) -> some View {
        if Review.enabled {
            content.background(ReviewProbe(id: id, context: page ?? context))
        } else {
            content
        }
    }
}

/// A view that knows the window and which item of which page it covers.
@MainActor
final class Probe {
    var id: ID?
    weak var context: PageContext?
    init(id: ID?, context: PageContext?) {
        self.id = id
        self.context = context
    }
}

#if os(macOS)
typealias PlatformView = NSView
typealias PlatformWindow = NSWindow
#else
typealias PlatformView = UIView
typealias PlatformWindow = UIWindow
#endif

/// A probe's view: draws nothing and takes no input.
final class ProbeView: PlatformView {
    var probe: Probe?

    #if os(macOS)
    override var isFlipped: Bool { true }
    override func hitTest(_ point: NSPoint) -> NSView? { nil }
    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        if window != nil { ReviewInspector.shared.add(self) }
    }

    /// Its visible part in window coordinates, or nil when hidden.
    var windowRect: CGRect? {
        guard window != nil, !isHiddenOrHasHiddenAncestor else { return nil }
        // visibleRect leaves out what enclosing scroll views clip; it is
        // not always inside the bounds.
        let r = convert(bounds, to: nil).intersection(convert(visibleRect, to: nil))
        return r.isNull || r.isEmpty ? nil : r
    }
    #else
    override func didMoveToWindow() {
        super.didMoveToWindow()
        isUserInteractionEnabled = false
        if window != nil { ReviewInspector.shared.add(self) }
    }

    /// Its part inside every clipping ancestor, in window coordinates, or
    /// nil when hidden.
    var windowRect: CGRect? {
        guard let window, !isHidden, alpha > 0 else { return nil }
        var r = convert(bounds, to: nil)
        var v = superview
        while let s = v {
            if s.isHidden || s.alpha == 0 { return nil }
            if s.clipsToBounds { r = r.intersection(s.convert(s.bounds, to: nil)) }
            v = s.superview
        }
        r = r.intersection(window.bounds)
        return r.isNull || r.isEmpty ? nil : r
    }
    #endif
}

#if os(macOS)
struct ReviewProbe: NSViewRepresentable {
    let id: ID?
    let context: PageContext?

    func makeNSView(context ctx: Context) -> ProbeView {
        let v = ProbeView()
        v.probe = Probe(id: id, context: context)
        return v
    }

    func updateNSView(_ v: ProbeView, context ctx: Context) {
        v.probe = Probe(id: id, context: context)
    }
}
#else
struct ReviewProbe: UIViewRepresentable {
    let id: ID?
    let context: PageContext?

    func makeUIView(context ctx: Context) -> ProbeView {
        let v = ProbeView()
        v.probe = Probe(id: id, context: context)
        return v
    }

    func updateUIView(_ v: ProbeView, context ctx: Context) {
        v.probe = Probe(id: id, context: context)
    }
}
#endif

/// The inspect mode of one window: the probes, the outline, the pick and
/// the note.
@MainActor
final class ReviewInspector: NSObject {
    static let shared = ReviewInspector()

    private let probes = NSHashTable<ProbeView>.weakObjects()
    private weak var window: PlatformWindow?
    private var outline: PlatformView?
    #if os(macOS)
    private var monitor: Any?
    #else
    private var catcher: UIView?
    /// Windows with the three-finger press installed.
    private let pressed = NSHashTable<UIWindow>.weakObjects()
    #endif

    /// How many toggle notifications arrived, for tests.
    private(set) var notified = 0

    private override init() {
        super.init()
        guard let folder = Review.folder else { return }
        log.notice("review capture on, folder \(folder.path, privacy: .public)")
        // `notifyutil -p dev.halyard.review.toggle` (on a simulator:
        // `xcrun simctl spawn <udid> notifyutil -p ...`) toggles inspect
        // mode in the key window, for hosts with no gesture to spare.
        CFNotificationCenterAddObserver(
            CFNotificationCenterGetDarwinNotifyCenter(), nil,
            { _, _, _, _, _ in
                DispatchQueue.main.async {
                    MainActor.assumeIsolated { ReviewInspector.shared.toggleFromNotification() }
                }
            }, Review.toggleNotification as CFString, nil, .deliverImmediately)
    }

    /// Makes the inspector listen for the toggle notification.
    static func start() { _ = shared }

    private func toggleFromNotification() {
        notified += 1
        toggle(keyWindow)
    }

    /// The window that has the keyboard, else the first visible one.
    private var keyWindow: PlatformWindow? {
        #if os(macOS)
        NSApp.keyWindow ?? NSApp.mainWindow ?? NSApp.windows.first { $0.isVisible }
        #else
        let windows = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.flatMap(\.windows)
        return windows.first { $0.isKeyWindow } ?? windows.first { !$0.isHidden }
        #endif
    }

    func add(_ v: ProbeView) { probes.add(v) }

    var inspecting: Bool { window != nil }

    /// Starts inspect mode in w, or ends it.
    func toggle(_ w: PlatformWindow?) {
        guard Review.enabled else { return }
        if inspecting {
            stop()
        } else if let w {
            start(w)
        }
    }

    /// The probe at point, in window coordinates of w, with its rect.
    func probe(at point: CGPoint, in w: PlatformWindow) -> (Probe?, CGRect)? {
        let shown = probes.allObjects.compactMap { v -> (ProbeView, CGRect)? in
            guard v.window === w, let r = v.windowRect else { return nil }
            return (v, r)
        }
        guard let i = Review.hit(point, shown.map { ($0.1, $0.0.probe?.id != nil) }) else { return nil }
        return (shown[i].0.probe, shown[i].1)
    }

    /// Builds the record of a pick at point in w, with the window image.
    private func pick(at point: CGPoint, in w: PlatformWindow) {
        hideOutline()
        let at = Date()
        let hit = probe(at: point, in: w)
        let snap = snapshot(w)
        stop()
        let context = hit?.0?.context
        let page = context?.session.page
        let (target, ancestors) = Review.target(hit?.0?.id, page: page, resolver: context?.resolver) { id in
            guard let context else { return [] }
            return id.map { context.blockActions($0) + context.markupActions($0) } ?? context.pageActions
        }
        let (version, app) = Review.appVersion
        var record = ReviewRecord(
            time: Review.timeString(at),
            client: .init(version: version, app: app, platform: Review.platform,
                window: .init(width: Double(w.frame.width), height: Double(w.frame.height),
                    scale: Double(snap?.scale ?? 1)),
                appearance: appearance(w), lang: context?.strings.lang),
            target: target, ancestors: ancestors)
        if let page {
            record.page = .init(path: page.path, title: page.title, position: page.position, halyard: page.halyard,
                lens: page.lens)
        }
        var files: [String: Data] = [:]
        if let snap, let hit {
            let r = Review.pixels(imageRect(hit.1, in: w), scale: snap.scale, in: snap.size)
            record.rect = r
            files["window.png"] = snap.png
            if r.width > 0, r.height > 0,
                let crop = snap.image.cropping(to: CGRect(x: r.x, y: r.y, width: r.width, height: r.height))
            {
                files["target.png"] = png(crop)
            }
        } else if let snap {
            files["window.png"] = snap.png
        }
        if let hit { showOutline(hit.1, in: w) }
        askNote(in: w) { [weak self] note in
            self?.hideOutline()
            guard let note, let dir = Review.folder else { return }
            record.note = note
            do {
                files["capture.json"] = try Review.json(record)
                let out = try Review.write(files, at: at, in: dir)
                log.notice("review capture saved to \(out.path, privacy: .public)")
            } catch {
                log.error("review capture not saved: \(error.localizedDescription, privacy: .public)")
            }
        }
    }

    private struct Snapshot {
        let image: CGImage
        let png: Data?
        let scale: CGFloat
        let size: CGSize
    }

    #if os(macOS)
    private func start(_ w: NSWindow) {
        window = w
        w.acceptsMouseMovedEvents = true
        NSCursor.crosshair.push()
        monitor = NSEvent.addLocalMonitorForEvents(matching: [.mouseMoved, .leftMouseDown, .keyDown]) { event in
            nonisolated(unsafe) let e = event
            let consumed = MainActor.assumeIsolated { ReviewInspector.shared.consumes(e) }
            return consumed ? nil : event
        }
    }

    private func stop() {
        guard window != nil else { return }
        if let monitor { NSEvent.removeMonitor(monitor) }
        monitor = nil
        window = nil
        NSCursor.pop()
        hideOutline()
    }

    /// Handles an event while inspecting, and reports whether it took it.
    private func consumes(_ event: NSEvent) -> Bool {
        guard let w = window else { return false }
        switch event.type {
        case .keyDown where event.keyCode == 53:  // Escape
            stop()
            return true
        case .mouseMoved where event.window === w:
            if let hit = probe(at: event.locationInWindow, in: w) {
                showOutline(hit.1, in: w)
            } else {
                hideOutline()
            }
            return false
        case .leftMouseDown where event.window === w:
            pick(at: event.locationInWindow, in: w)
            return true
        default:
            return false
        }
    }

    /// The view the window image is drawn from: the frame view, so the
    /// title bar and toolbar are in it.
    private func frameView(_ w: NSWindow) -> NSView? { w.contentView?.superview ?? w.contentView }

    private func snapshot(_ w: NSWindow) -> Snapshot? {
        guard let v = frameView(w), let rep = v.bitmapImageRepForCachingDisplay(in: v.bounds) else { return nil }
        v.cacheDisplay(in: v.bounds, to: rep)
        guard let image = rep.cgImage, v.bounds.width > 0 else { return nil }
        return Snapshot(image: image, png: rep.representation(using: .png, properties: [:]),
            scale: CGFloat(image.width) / v.bounds.width, size: v.bounds.size)
    }

    /// A rect in window coordinates as points from the image's top left.
    private func imageRect(_ r: CGRect, in w: NSWindow) -> CGRect {
        guard let v = frameView(w) else { return r }
        let f = v.convert(r, from: nil)
        return v.isFlipped ? f : CGRect(x: f.minX, y: v.bounds.height - f.maxY, width: f.width, height: f.height)
    }

    private func png(_ image: CGImage) -> Data? {
        NSBitmapImageRep(cgImage: image).representation(using: .png, properties: [:])
    }

    private func appearance(_ w: NSWindow) -> String {
        w.effectiveAppearance.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua ? "dark" : "light"
    }

    private func showOutline(_ r: CGRect, in w: NSWindow) {
        guard let v = frameView(w) else { return }
        let o = outline ?? {
            let o = OutlineView()
            o.wantsLayer = true
            o.layer?.borderColor = NSColor.systemPink.cgColor
            o.layer?.borderWidth = 2
            o.layer?.cornerRadius = 3
            return o
        }()
        o.frame = v.convert(r, from: nil).insetBy(dx: -2, dy: -2)
        if o.superview !== v { v.addSubview(o, positioned: .above, relativeTo: nil) }
        outline = o
    }

    private func hideOutline() {
        outline?.removeFromSuperview()
    }

    private func askNote(in w: NSWindow, _ done: @escaping (String?) -> Void) {
        let alert = NSAlert()
        alert.messageText = "Review note"
        alert.informativeText = "Optional. Return saves, Escape cancels."
        let field = NSTextField(frame: NSRect(x: 0, y: 0, width: 320, height: 24))
        field.placeholderString = "What is wrong here?"
        alert.accessoryView = field
        alert.addButton(withTitle: "Save")
        alert.addButton(withTitle: "Cancel").keyEquivalent = "\u{1b}"
        alert.window.initialFirstResponder = field
        alert.beginSheetModal(for: w) { response in
            MainActor.assumeIsolated {
                done(response == .alertFirstButtonReturn ? field.stringValue : nil)
            }
        }
    }
    #else
    /// Installs the three-finger long press on w.
    func install(_ w: UIWindow) {
        guard Review.enabled, !pressed.contains(w) else { return }
        pressed.add(w)
        let press = UILongPressGestureRecognizer(target: self, action: #selector(pressedThree(_:)))
        press.numberOfTouchesRequired = 3
        press.cancelsTouchesInView = false
        w.addGestureRecognizer(press)
    }

    @objc private func pressedThree(_ g: UILongPressGestureRecognizer) {
        if g.state == .began { toggle(g.view as? UIWindow) }
    }

    private func start(_ w: UIWindow) {
        window = w
        let c = Catcher(frame: w.bounds)
        c.autoresizingMask = [.flexibleWidth, .flexibleHeight]
        c.backgroundColor = .clear
        c.layer.borderColor = UIColor.systemPink.cgColor
        c.layer.borderWidth = 3
        c.tapped = { [weak self] point in self?.tapped(point) }
        w.addSubview(c)
        catcher = c
    }

    private func stop() {
        catcher?.removeFromSuperview()
        catcher = nil
        window = nil
    }

    private func tapped(_ point: CGPoint) {
        guard let w = window else { return }
        catcher?.removeFromSuperview()
        pick(at: point, in: w)
    }

    private func snapshot(_ w: UIWindow) -> Snapshot? {
        let format = UIGraphicsImageRendererFormat()
        format.scale = w.screen.scale
        let image = UIGraphicsImageRenderer(bounds: w.bounds, format: format).image { _ in
            _ = w.drawHierarchy(in: w.bounds, afterScreenUpdates: true)
        }
        guard let cg = image.cgImage else { return nil }
        return Snapshot(image: cg, png: image.pngData(), scale: format.scale, size: w.bounds.size)
    }

    private func imageRect(_ r: CGRect, in w: UIWindow) -> CGRect { r }

    private func png(_ image: CGImage) -> Data? { UIImage(cgImage: image).pngData() }

    private func appearance(_ w: UIWindow) -> String {
        w.traitCollection.userInterfaceStyle == .dark ? "dark" : "light"
    }

    private func showOutline(_ r: CGRect, in w: UIWindow) {
        let o = outline ?? {
            let o = UIView()
            o.isUserInteractionEnabled = false
            o.layer.borderColor = UIColor.systemPink.cgColor
            o.layer.borderWidth = 2
            o.layer.cornerRadius = 3
            return o
        }()
        o.frame = r.insetBy(dx: -2, dy: -2)
        w.addSubview(o)
        outline = o
    }

    private func hideOutline() {
        outline?.removeFromSuperview()
    }

    private func askNote(in w: UIWindow, _ done: @escaping (String?) -> Void) {
        let alert = UIAlertController(title: "Review note", message: "Optional.", preferredStyle: .alert)
        alert.addTextField { $0.placeholder = "What is wrong here?" }
        alert.addAction(UIAlertAction(title: "Cancel", style: .cancel) { _ in done(nil) })
        let save = UIAlertAction(title: "Save", style: .default) { [weak alert] _ in
            done(alert?.textFields?.first?.text ?? "")
        }
        alert.addAction(save)
        alert.preferredAction = save
        var top = w.rootViewController
        while let next = top?.presentedViewController { top = next }
        top?.present(alert, animated: true)
    }
    #endif
}

#if os(iOS)
/// Covers the window in inspect mode and takes its taps.
private final class Catcher: UIView {
    var tapped: ((CGPoint) -> Void)?

    override func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent?) {}
    override func touchesMoved(_ touches: Set<UITouch>, with event: UIEvent?) {}
    override func touchesEnded(_ touches: Set<UITouch>, with event: UIEvent?) {
        guard let t = touches.first, let w = window else { return }
        tapped?(t.location(in: w))
    }
}
#endif

#if os(macOS)
/// The outline of a block: draws its border and takes no input.
private final class OutlineView: NSView {
    override func hitTest(_ point: NSPoint) -> NSView? { nil }
}
#endif

/// Cmd+Opt+I toggles inspect mode in the window of the app; on iOS a
/// three-finger long press does too. Draws nothing.
struct ReviewShortcut: View {
    @State private var probe = WindowBox()

    var body: some View {
        if Review.enabled {
            ZStack {
                WindowReader(box: probe)
                Button("Inspect") { ReviewInspector.shared.toggle(probe.window) }
                    .keyboardShortcut("i", modifiers: [.command, .option])
            }
            .frame(width: 0, height: 0)
            .opacity(0)
            .accessibilityHidden(true)
            .onAppear { ReviewInspector.start() }
        }
    }
}

@MainActor
final class WindowBox {
    weak var view: PlatformView?
    var window: PlatformWindow? { view?.window }
}

#if os(macOS)
private struct WindowReader: NSViewRepresentable {
    let box: WindowBox
    func makeNSView(context: Context) -> NSView {
        let v = NSView()
        box.view = v
        return v
    }
    func updateNSView(_ v: NSView, context: Context) { box.view = v }
}
#else
private final class InstallingView: UIView {
    override func didMoveToWindow() {
        super.didMoveToWindow()
        if let window { ReviewInspector.shared.install(window) }
    }
}

private struct WindowReader: UIViewRepresentable {
    let box: WindowBox
    func makeUIView(context: Context) -> UIView {
        let v = InstallingView()
        box.view = v
        return v
    }
    func updateUIView(_ v: UIView, context: Context) { box.view = v }
}

extension UIWindow {
    /// A shake toggles inspect mode (the Simulator: Device > Shake).
    open override func motionEnded(_ motion: UIEvent.EventSubtype, with event: UIEvent?) {
        if motion == .motionShake, Review.enabled {
            MainActor.assumeIsolated { ReviewInspector.shared.toggle(self) }
        }
        super.motionEnded(motion, with: event)
    }
}
#endif

#endif
