import Halyard
import ImageIO
import SwiftUI

/// An image from a server path, such as a row's thumbnail (vocabulary 2),
/// fetched with the user's credentials. Only a path that passes the path
/// rules of spec 10.1 loads; the token never goes to another address.
/// While it loads, or when it fails, content gets nil.
public struct ServerImage<Content: View>: View {
    let path: String
    let maxPixelSize: Int
    let content: (Image?) -> Content
    @Environment(PageContext.self) private var context
    @State private var image: CGImage?

    /// content draws the image, or what shows without one. maxPixelSize
    /// bounds the longer side of the decoded image.
    public init(_ path: String, maxPixelSize: Int = 256, @ViewBuilder content: @escaping (Image?) -> Content) {
        self.path = path
        self.maxPixelSize = maxPixelSize
        self.content = content
    }

    public var body: some View {
        content(image.map { Image(decorative: $0, scale: 1) })
            .task(id: path) { image = await context.image(path, maxPixelSize: maxPixelSize) }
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
