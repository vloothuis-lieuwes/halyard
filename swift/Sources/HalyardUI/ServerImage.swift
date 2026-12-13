import Halyard
import ImageIO
import SwiftUI

/// An image from a server path, such as a row's thumbnail (vocabulary 2),
/// fetched with the user's credentials: a bitmap, or SVG, which is drawn
/// without its scripts and references. Only a path that passes the path
/// rules of spec 10.1 loads; the token never goes to another address.
/// While it loads, or when it fails, content gets nil.
public struct ServerImage<Content: View>: View {
    let path: String
    let maxPixelSize: Int
    let content: (LoadedImage?) -> Content
    @Environment(PageContext.self) private var context: PageContext?
    @Environment(\.displayScale) private var scale
    @State private var loaded: (path: String, image: LoadedImage?)?

    /// content draws the image, or what shows without one. maxPixelSize
    /// bounds the longer side of the decoded image.
    public init(_ path: String, maxPixelSize: Int = 256, @ViewBuilder content: @escaping (Image?) -> Content) {
        self.init(path: path, maxPixelSize: maxPixelSize) { content($0?.image) }
    }

    init(path: String, maxPixelSize: Int, @ViewBuilder content: @escaping (LoadedImage?) -> Content) {
        self.path = path
        self.maxPixelSize = maxPixelSize
        self.content = content
    }

    public var body: some View {
        // Never the image of the path before.
        content(loaded?.path == path ? loaded?.image : nil)
            .task(id: path) {
                let image = await context?.image(path, maxPixelSize: maxPixelSize, scale: scale)
                if !Task.isCancelled { loaded = (path, image) }
            }
    }
}

/// An image from a server path at its own size, made smaller to fit the
/// column and maxHeight, as a browser shows it. It is named by alt. While it
/// loads, when it fails and when it is over a limit, alt shows as text.
///
/// Drawings often have black lines on no background, so in a dark theme the
/// image gets a white one.
public struct ServerPicture: View {
    let path: String
    let alt: String
    let maxHeight: CGFloat
    @Environment(\.colorScheme) private var scheme

    public init(_ path: String, alt: String, maxHeight: CGFloat = .infinity) {
        self.path = path
        self.alt = alt
        self.maxHeight = maxHeight
    }

    public var body: some View {
        ServerImage(path: path, maxPixelSize: 2048) { loaded in
            if let loaded {
                let dark = scheme == .dark
                loaded.image.resizable().scaledToFit()
                    .frame(maxWidth: min(loaded.size.width, maxHeight * loaded.size.width / loaded.size.height))
                    .padding(dark ? 8 : 0)
                    .background(dark ? Color.white : .clear, in: RoundedRectangle(cornerRadius: 8))
                    .accessibilityLabel(Text(verbatim: alt))
                    .accessibilityHidden(alt.isEmpty)
            } else if !alt.isEmpty {
                Text(verbatim: alt).italic().foregroundStyle(.secondary)
            }
        }
    }
}

extension ServerImage where Content == AnyView {
    /// The image filling its frame, or nothing. label names it for
    /// accessibility; without one it is decorative.
    public init(_ path: String, label: String? = nil, maxPixelSize: Int = 256) {
        self.init(path, maxPixelSize: maxPixelSize) { image in filled(image, label: label) }
    }
}

private func filled(_ image: Image?, label: String?) -> AnyView {
    guard let image else { return AnyView(Color.clear) }
    let view = image.resizable().scaledToFill()
    if let label { return AnyView(view.accessibilityLabel(Text(verbatim: label))) }
    return AnyView(view.accessibilityHidden(true))
}

/// The most pixels an image may have before it is decoded.
let maxImagePixels = 50_000_000

/// Decodes data as an image whose longer side is at most maxPixelSize, or
/// nil when it is not an image or has too many pixels. It reads the size
/// first, so a small file cannot make a huge decode.
func decodeThumbnail(_ data: Data, maxPixelSize: Int) -> CGImage? {
    guard let src = CGImageSourceCreateWithData(data as CFData, [kCGImageSourceShouldCache: false] as CFDictionary),
        CGImageSourceGetType(src) != nil, CGImageSourceGetCount(src) > 0,
        let props = CGImageSourceCopyPropertiesAtIndex(src, 0, nil) as? [CFString: Any],
        let w = props[kCGImagePropertyPixelWidth] as? Int, let h = props[kCGImagePropertyPixelHeight] as? Int,
        w > 0, h > 0, w <= maxImagePixels / h
    else { return nil }
    let opts: [CFString: Any] = [
        kCGImageSourceCreateThumbnailFromImageAlways: true,
        kCGImageSourceCreateThumbnailWithTransform: true,
        kCGImageSourceShouldCacheImmediately: true,
        kCGImageSourceThumbnailMaxPixelSize: max(1, min(maxPixelSize, 4096)),
    ]
    return CGImageSourceCreateThumbnailAtIndex(src, 0, opts as CFDictionary)
}
