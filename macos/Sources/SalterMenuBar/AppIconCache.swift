import AppKit

/// `.app` yolundan gerçek macOS uygulama ikonlarını önbellekler.
@MainActor
final class AppIconCache {
    static let shared = AppIconCache()

    private var cache: [String: NSImage] = [:]

    func icon(forPath path: String) -> NSImage {
        let key = path.isEmpty ? "__default__" : path
        if let cached = cache[key] {
            return cached
        }
        let img: NSImage
        if !path.isEmpty, FileManager.default.fileExists(atPath: path) {
            img = NSWorkspace.shared.icon(forFile: path)
        } else {
            img = NSWorkspace.shared.icon(for: .applicationBundle)
        }
        img.size = NSSize(width: 24, height: 24)
        cache[key] = img
        return img
    }
}
