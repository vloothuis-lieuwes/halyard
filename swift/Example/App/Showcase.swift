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

/// A picture drawn from a palette and an SF Symbol.
struct PosterArt: View {
    let palette: String
    let symbol: String
    let iconSize: CGFloat

    var body: some View {
        let colors = paletteColors(palette)
        ZStack {
            LinearGradient(colors: colors, startPoint: .topLeading, endPoint: .bottomTrailing)
            RadialGradient(colors: [.white.opacity(0.35), .clear], center: .topTrailing, startRadius: 0, endRadius: 260)
            Image(systemName: symbol)
                .font(.system(size: iconSize, weight: .light))
                .foregroundStyle(.white.opacity(0.9))
                .shadow(color: .black.opacity(0.25), radius: 12, y: 6)
        }
    }
}

/// poster@1: a thumbnail with the title below, or a large picture with the title on top.
struct PosterView: View {
    let item: BlockItem<Tasks.PosterV1>

    var body: some View {
        let p = item.props
        switch p.size {
        case .card:
            VStack(alignment: .leading, spacing: 8) {
                PosterArt(palette: p.palette.rawValue, symbol: p.symbol.rawValue, iconSize: 44)
                    .frame(height: 150)
                    .clipShape(RoundedRectangle(cornerRadius: 16, style: .continuous))
                Text(verbatim: item.label).font(.headline)
                if !p.subtitle.isEmpty {
                    Text(verbatim: p.subtitle).font(.subheadline).foregroundStyle(.secondary)
                }
            }
            .padding(.vertical, 4)
        case .hero:
            ZStack(alignment: .bottomLeading) {
                PosterArt(palette: p.palette.rawValue, symbol: p.symbol.rawValue, iconSize: 120)
                LinearGradient(colors: [.clear, .black.opacity(0.7)], startPoint: .center, endPoint: .bottom)
                VStack(alignment: .leading, spacing: 4) {
                    if !p.subtitle.isEmpty {
                        Text(verbatim: p.subtitle.uppercased())
                            .font(.caption.weight(.bold)).tracking(1.5)
                            .foregroundStyle(.white.opacity(0.8))
                    }
                    Text(verbatim: item.label)
                        .font(.system(size: 40, weight: .heavy, design: .rounded))
                        .foregroundStyle(.white)
                        .minimumScaleFactor(0.6)
                }
                .padding(20)
            }
            .frame(height: 420)
            .clipShape(RoundedRectangle(cornerRadius: 22, style: .continuous))
        }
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
            VStack(alignment: .leading, spacing: 2) {
                if !p.kicker.isEmpty {
                    Text(verbatim: p.kicker.uppercased()).font(.caption2.weight(.bold)).tracking(1.2)
                        .foregroundStyle(colors[0])
                }
                Text(verbatim: item.label).font(.title3.weight(.semibold))
            }
            .padding(.vertical, 2)
        case .display:
            VStack(alignment: .leading, spacing: 10) {
                if !p.kicker.isEmpty {
                    Text(verbatim: p.kicker.uppercased()).font(.footnote.weight(.heavy)).tracking(3)
                        .foregroundStyle(colors[0])
                }
                // The hue drifts slowly and never flashes; it stands still with reduced motion.
                TimelineView(.animation(paused: reduceMotion)) { context in
                    let t = context.date.timeIntervalSinceReferenceDate
                    Text(verbatim: item.label)
                        .font(.system(size: 54, weight: .black, design: .serif))
                        .italic()
                        .lineSpacing(-6)
                        .foregroundStyle(LinearGradient(colors: colors + [colors[0]], startPoint: .leading, endPoint: .trailing))
                        .hueRotation(.degrees(reduceMotion ? 0 : sin(t / 2.5) * 45))
                        .minimumScaleFactor(0.5)
                }
            }
            .padding(.vertical, 12)
        }
    }
}
