import Halyard
import HalyardUI
import SwiftUI

/// The colours of a palette of the tasks vocabulary. The server names a
/// palette; the app draws the art itself (swift/MATCH.md section 8).
func paletteColors(_ name: String) -> [Color] {
    switch name {
    case "ocean": [Color(red: 0.03, green: 0.25, blue: 0.55), Color(red: 0.12, green: 0.72, blue: 0.86)]
    case "forest": [Color(red: 0.04, green: 0.26, blue: 0.16), Color(red: 0.55, green: 0.80, blue: 0.36)]
    case "ember": [Color(red: 0.50, green: 0.06, blue: 0.12), Color(red: 1.00, green: 0.60, blue: 0.18)]
    case "mono": [Color(white: 0.08), Color(white: 0.55)]
    default: [Color(red: 0.28, green: 0.10, blue: 0.50), Color(red: 1.00, green: 0.45, blue: 0.48)]
    }
}

extension EnvironmentValues {
    /// Set by the parallax@1 decoration; pictures inside it read it.
    @Entry var parallax = false
}

/// A picture drawn from a palette and an SF Symbol.
struct PosterArt: View {
    let palette: String
    let symbol: String
    let iconSize: CGFloat
    @Environment(\.parallax) private var parallax
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        let colors = paletteColors(palette)
        let moves = parallax && !reduceMotion
        ZStack {
            LinearGradient(colors: colors, startPoint: .topLeading, endPoint: .bottomTrailing)
            RadialGradient(colors: [.white.opacity(0.35), .clear], center: .topTrailing, startRadius: 0, endRadius: 260)
            Image(systemName: symbol)
                .font(.system(size: iconSize, weight: .light))
                .foregroundStyle(.white.opacity(0.9))
                .shadow(color: .black.opacity(0.25), radius: 12, y: 6)
                // Only the symbol moves, so no edge of the picture shows.
                .visualEffect { symbol, proxy in
                    let middle = proxy.frame(in: .scrollView).midY
                    return symbol.offset(y: moves ? min(max((middle - 350) * -0.07, -18), 18) : 0)
                }
        }
    }
}

/// A card that shrinks a little under the finger, then opens its page.
/// Without an open action it is the content alone.
struct Pressable<P, Content: View>: View {
    let item: BlockItem<P>
    @ViewBuilder let content: Content

    var body: some View {
        if let open = item.actions.first(where: { $0.kind == "open" && !($0.to ?? "").isEmpty }) {
            Button { item.perform(open) } label: { content.contentShape(Rectangle()) }
                .buttonStyle(PressStyle())
        } else {
            content
        }
    }
}

private struct PressStyle: ButtonStyle {
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .scaleEffect(configuration.isPressed && !reduceMotion ? 0.96 : 1)
            .animation(.spring(duration: 0.25, bounce: 0.4), value: configuration.isPressed)
    }
}

/// Fades and rises into place after the zoom, later for a higher step.
private struct SettleIn: ViewModifier {
    let step: Int
    @State private var settled = false
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    func body(content: Content) -> some View {
        content
            .opacity(settled || reduceMotion ? 1 : 0)
            .offset(y: settled || reduceMotion ? 0 : 14)
            .onAppear {
                withAnimation(.spring(duration: 0.45).delay(0.25 + Double(step) * 0.09)) { settled = true }
            }
    }
}

/// poster@1: a thumbnail with the title below, or a large picture with the title on top.
struct PosterView: View {
    let item: BlockItem<Tasks.PosterV1>
    @State private var showing = false
    /// Where the hero picture is on screen; the slideshow moves out of it.
    @State private var frame = CGRect.zero

    /// The slideshow takes the first 20 shots only (swift/SLIDESHOW.md).
    private var shots: [Tasks.Shot] { Array(item.props.shots.prefix(20)) }

    var body: some View {
        let p = item.props
        switch p.size {
        case .card:
            Pressable(item: item) {
                VStack(alignment: .leading, spacing: 8) {
                    PosterArt(palette: p.palette.rawValue, symbol: p.symbol.rawValue, iconSize: 44)
                        .frame(height: 150)
                        .clipShape(RoundedRectangle(cornerRadius: 16, style: .continuous))
                    Text(verbatim: (item.name ?? "")).font(.headline)
                    if !p.subtitle.isEmpty {
                        Text(verbatim: p.subtitle).font(.subheadline).foregroundStyle(.secondary)
                    }
                }
                .padding(.vertical, 4)
            }
        case .hero:
            ZStack {
                PosterArt(palette: p.palette.rawValue, symbol: p.symbol.rawValue, iconSize: 120)
                HeroTitle(title: (item.name ?? ""), subtitle: p.subtitle, settles: true)
            }
            .frame(height: 420)
            .clipShape(RoundedRectangle(cornerRadius: 22, style: .continuous))
            .overlay(alignment: .topTrailing) { if !shots.isEmpty { photosButton } }
            .contentShape(Rectangle())
            .onTapGesture { open() }
            // The slideshow draws the picture while it is up.
            .opacity(showing ? 0 : 1)
            .onGeometryChange(for: CGRect.self) { $0.frame(in: .global) } action: { frame = $0 }
            .fullScreenCover(isPresented: $showing) {
                Slideshow(label: (item.name ?? ""), subtitle: p.subtitle, first: (p.palette.rawValue, p.symbol.rawValue), shots: shots, source: frame)
                    .presentationBackground(.clear)
            }
            .onChange(of: shots.isEmpty) { _, empty in if empty { showing = false } }
        }
    }
}

extension PosterView {
    /// The cover appears at once; the slideshow animates the picture itself.
    private func open() {
        guard !shots.isEmpty else { return }
        withoutAnimation { showing = true }
    }

    /// Shows that the picture opens, and is the way in for VoiceOver.
    private var photosButton: some View {
        Button { open() } label: {
            Label("\(shots.count + 1)", systemImage: "photo.on.rectangle")
                .font(.footnote.weight(.semibold))
                .foregroundStyle(.white)
                .padding(.horizontal, 10).padding(.vertical, 6)
                .background(.ultraThinMaterial, in: Capsule())
        }
        .buttonStyle(.plain)
        .padding(12)
        .accessibilityLabel("Show \(shots.count + 1) photos")
    }
}

private func withoutAnimation(_ body: () -> Void) {
    var transaction = Transaction()
    transaction.disablesAnimations = true
    withTransaction(transaction, body)
}

/// The shade and the titles on a hero picture.
private struct HeroTitle: View {
    let title: String
    let subtitle: String
    let settles: Bool

    var body: some View {
        ZStack(alignment: .bottomLeading) {
            LinearGradient(colors: [.clear, .black.opacity(0.7)], startPoint: .center, endPoint: .bottom)
            VStack(alignment: .leading, spacing: 4) {
                if !subtitle.isEmpty {
                    Text(verbatim: subtitle.uppercased())
                        .font(.caption.weight(.bold)).tracking(1.5)
                        .foregroundStyle(.white.opacity(0.8))
                        .modifier(Settle(step: 0, on: settles))
                }
                Text(verbatim: title)
                    .font(.system(size: 40, weight: .heavy, design: .rounded))
                    .foregroundStyle(.white)
                    .minimumScaleFactor(0.6)
                    .modifier(Settle(step: 1, on: settles))
            }
            .padding(20)
        }
    }
}

private struct Settle: ViewModifier {
    let step: Int
    let on: Bool

    func body(content: Content) -> some View {
        if on { content.modifier(SettleIn(step: step)) } else { content }
    }
}

/// The pictures of a poster, full screen, paged sideways. The first is the
/// poster's own. Opening moves the picture from `source` to the screen while
/// the poster's titles fade out; closing does the reverse. A drag down or up
/// moves the picture with the finger. With reduced motion it only fades.
private struct Slideshow: View {
    let label: String
    let subtitle: String
    let first: (palette: String, symbol: String)
    let shots: [Tasks.Shot]
    let source: CGRect
    @State private var page: Int? = 0
    /// 0: on the poster. 1: full screen.
    @State private var progress: CGFloat = 0
    /// True when the pager shows; else the moving picture does.
    @State private var resting = false
    @State private var drag = CGSize.zero
    /// Set by the first movement of a drag: whether it is a vertical one.
    @State private var vertical: Bool?
    /// Falls back to false also when the system cancels a drag.
    @GestureState private var dragging = false
    @Environment(\.dismiss) private var dismiss
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    private var current: Int { min(page ?? 0, shots.count) }

    var body: some View {
        ZStack {
            GeometryReader { geometry in
                let screen = CGRect(origin: .zero, size: geometry.size)
                let pulled = min(abs(drag.height) / screen.height, 1)
                ZStack {
                    Color.black.opacity(progress * (1 - pulled))
                    pager
                        .opacity(resting && drag == .zero ? 1 : 0)
                    if !resting || drag != .zero {
                        moving(in: screen, pulled: pulled)
                    }
                }
            }
            .ignoresSafeArea()
            // Outside the reader, so the controls stay inside the safe area.
            chrome
                .opacity(resting && drag == .zero ? 1 : 0)
        }
        .simultaneousGesture(pull)
        // A cancelled drag has no end; put the picture and the controls back.
        .onChange(of: dragging) { _, dragging in
            if !dragging && vertical != nil {
                vertical = nil
                withAnimation(.spring(duration: 0.3)) { drag = .zero }
            }
        }
        .accessibilityAction(.escape) { close() }
        .onAppear {
            withAnimation(.spring(duration: 0.45)) { progress = 1 } completion: { resting = true }
        }
        // A live frame can shorten the list under the selected picture.
        .onChange(of: shots.count) { _, count in if (page ?? 0) > count { page = count } }
    }

    private var pager: some View {
        ScrollView(.horizontal) {
            LazyHStack(spacing: 0) {
                ForEach(0...shots.count, id: \.self) { i in
                    picture(i).containerRelativeFrame([.horizontal, .vertical])
                }
            }
            .scrollTargetLayout()
        }
        .scrollTargetBehavior(.paging)
        .scrollPosition(id: $page)
        .scrollIndicators(.hidden)
        .scrollDisabled(vertical == true)
        .ignoresSafeArea()
    }

    /// The picture on its way: the selected picture drawn at the size it has
    /// now, with the poster's own face fading over it near the poster.
    private func moving(in screen: CGRect, pulled: CGFloat) -> some View {
        let t = reduceMotion ? 1 : progress
        func mix(_ a: CGFloat, _ b: CGFloat) -> CGFloat { a + (b - a) * t }
        let scale = 1 - pulled * 0.4
        let width = mix(source.width, screen.width * scale)
        let height = mix(source.height, screen.height * scale)
        let x = mix(source.midX, screen.midX + drag.width)
        let y = mix(source.midY, screen.midY + drag.height)
        return ZStack {
            picture(current)
            ZStack {
                PosterArt(palette: first.palette, symbol: first.symbol, iconSize: 120)
                    .environment(\.parallax, false)
                HeroTitle(title: label, subtitle: subtitle, settles: false)
            }
            .opacity(reduceMotion ? 0 : 1 - progress)
            .accessibilityHidden(true)
        }
        .frame(width: width, height: height)
        .clipShape(RoundedRectangle(cornerRadius: mix(22, pulled > 0 ? 32 : 0), style: .continuous))
        .position(x: x, y: y)
        .opacity(reduceMotion ? progress : 1)
        .allowsHitTesting(false)
    }

    private var chrome: some View {
        ZStack {
            Button { close() } label: { Image(systemName: "xmark.circle.fill").font(.largeTitle) }
                .tint(.white)
                .accessibilityLabel("Close")
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topTrailing)
            VStack(spacing: 6) {
                if current > 0, !shots[current - 1].caption.isEmpty {
                    Text(verbatim: shots[current - 1].caption).lineLimit(3).multilineTextAlignment(.center)
                }
                Text(verbatim: "\(current + 1) / \(shots.count + 1)").font(.footnote.monospacedDigit())
            }
            .foregroundStyle(.white)
            .shadow(radius: 4)
            .accessibilityHidden(true)
            .frame(maxHeight: .infinity, alignment: .bottom)
        }
        .padding()
    }

    private var pull: some Gesture {
        DragGesture(minimumDistance: 12)
            .updating($dragging) { _, dragging, _ in dragging = true }
            .onChanged { value in
                let isVertical = vertical ?? (abs(value.translation.height) > abs(value.translation.width))
                vertical = isVertical
                if isVertical && resting { drag = value.translation }
            }
            .onEnded { value in
                let far = abs(value.predictedEndTranslation.height) > 220
                if vertical == true && resting && far {
                    close()
                } else {
                    withAnimation(.spring(duration: 0.3)) { drag = .zero }
                }
                vertical = nil
            }
    }

    private func close() {
        resting = false
        withAnimation(.spring(duration: 0.4)) {
            progress = 0
            drag = .zero
        } completion: {
            withoutAnimation { dismiss() }
        }
    }

    private func picture(_ i: Int) -> some View {
        let shot = i == 0 ? nil : shots[i - 1]
        let caption = shot?.caption ?? label
        return PosterArt(palette: shot?.palette.rawValue ?? first.palette, symbol: shot?.symbol.rawValue ?? first.symbol, iconSize: 120)
            // The cover draws without parallax.
            .environment(\.parallax, false)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(Text(verbatim: caption.isEmpty ? "Picture \(i + 1)" : caption))
            .accessibilityAddTraits(.isImage)
    }
}

/// headline@1: a plain title, or display type with a slow colour shift.
struct HeadlineView: View {
    let item: BlockItem<Tasks.HeadlineV1>
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        let p = item.props
        let colors = paletteColors(p.palette.rawValue)
        switch p.size {
        case .line:
            Pressable(item: item) {
                VStack(alignment: .leading, spacing: 2) {
                    if !p.kicker.isEmpty {
                        Text(verbatim: p.kicker.uppercased()).font(.caption2.weight(.bold)).tracking(1.2)
                            .foregroundStyle(colors[0])
                    }
                    Text(verbatim: (item.name ?? "")).font(.title3.weight(.semibold))
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.vertical, 2)
            }
        case .display:
            VStack(alignment: .leading, spacing: 10) {
                if !p.kicker.isEmpty {
                    Text(verbatim: p.kicker.uppercased()).font(.footnote.weight(.heavy)).tracking(3)
                        .foregroundStyle(colors[0])
                        .modifier(SettleIn(step: 0))
                }
                // The hue drifts slowly and never flashes; it stands still with reduced motion.
                TimelineView(.animation(paused: reduceMotion)) { context in
                    let t = context.date.timeIntervalSinceReferenceDate
                    Text(verbatim: (item.name ?? ""))
                        .font(.system(size: 54, weight: .black, design: .serif))
                        .italic()
                        .lineSpacing(-6)
                        .foregroundStyle(LinearGradient(colors: colors + [colors[0]], startPoint: .leading, endPoint: .trailing))
                        .hueRotation(.degrees(reduceMotion ? 0 : sin(t / 2.5) * 45))
                        .minimumScaleFactor(0.5)
                }
                .modifier(SettleIn(step: 1))
            }
            .padding(.vertical, 12)
        }
    }
}
