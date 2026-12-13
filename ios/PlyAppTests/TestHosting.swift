import SwiftUI
import UIKit
import XCTest

/// What the app-hosted tests share to put a view on the screen, wait for it, and draw it: one copy of the
/// scene lookup, the key window, the settle loops and the snapshot.
@MainActor
enum TestHosting {
    /// The app's own window scene, the one every hosted window joins.
    static func scene() throws -> UIWindowScene {
        try XCTUnwrap(
            UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first,
            "The test host has no window scene"
        )
    }

    /// A window on the app's scene, not yet shown: `show(_:in:)` puts a root in it.
    static func window() throws -> UIWindow {
        UIWindow(windowScene: try scene())
    }

    /// Makes `root` the window's root and the window the key, visible one.
    static func show(_ root: UIViewController, in window: UIWindow) {
        window.rootViewController = root
        window.makeKeyAndVisible()
    }

    /// A key window on the app's scene showing `root`. The caller hides it when done.
    static func host(_ root: UIViewController) throws -> UIWindow {
        let window = try window()
        show(root, in: window)
        return window
    }

    /// Runs the main run loop in `step`s, laying `window` out between them, until `ready` holds or `timeout`
    /// passes. Returns whether it held.
    @discardableResult
    static func settle(
        _ window: UIWindow?,
        timeout: TimeInterval = 3,
        step: TimeInterval = 0.02,
        until ready: () -> Bool
    ) -> Bool {
        let deadline = Date().addingTimeInterval(timeout)
        while Date() < deadline, !ready() {
            window?.layoutIfNeeded()
            RunLoop.current.run(until: Date().addingTimeInterval(step))
        }
        return ready()
    }

    /// Runs the main run loop for `seconds`, so animations, timers and callbacks land.
    static func spin(_ seconds: TimeInterval) {
        RunLoop.current.run(until: Date().addingTimeInterval(seconds))
    }

    /// The async form of `settle`: up to `attempts` checks, laying `window` out before each and sleeping
    /// `interval` after each miss. Returns whether `ready` held.
    @discardableResult
    static func poll(
        _ window: UIWindow?,
        attempts: Int = 50,
        every interval: Duration = .milliseconds(20),
        until ready: () -> Bool
    ) async throws -> Bool {
        for _ in 0..<attempts {
            window?.layoutIfNeeded()
            if ready() { return true }
            try await Task.sleep(for: interval)
        }
        return ready()
    }

    /// `view` drawn as the screen shows it, after pending updates. `rect` (in `view`'s coordinates) crops the
    /// image; the whole view by default.
    static func snapshot(
        _ view: UIView,
        cropping rect: CGRect? = nil,
        format: UIGraphicsImageRendererFormat? = nil
    ) -> UIImage {
        let bounds = rect ?? view.bounds
        let renderer = format.map { UIGraphicsImageRenderer(bounds: bounds, format: $0) }
            ?? UIGraphicsImageRenderer(bounds: bounds)
        return renderer.image { _ in
            view.drawHierarchy(in: view.bounds, afterScreenUpdates: true)
        }
    }
}

/// An image's pixels redrawn into 8-bit RGBA (premultiplied, device RGB), top row first, so a test reads
/// channels in a known order whatever the source's own format.
nonisolated struct Raster {
    let width: Int
    let height: Int
    /// Four bytes a pixel, red first, rows top to bottom.
    let pixels: [UInt8]
    /// Pixels per point of the image it was read from (1 for a `CGImage`). A `var` so the `UIImage`
    /// initializer can set it after delegating to the `CGImage` one.
    var scale: CGFloat

    init(_ image: CGImage) throws {
        width = image.width
        height = image.height
        scale = 1
        let context = try Self.context(width: width, height: height)
        context.draw(image, in: CGRect(x: 0, y: 0, width: width, height: height))
        let data = try XCTUnwrap(context.data, "The bitmap context has no memory")
        pixels = Array(UnsafeBufferPointer(start: data.assumingMemoryBound(to: UInt8.self), count: width * height * 4))
    }

    init(_ image: UIImage) throws {
        let cgImage = try XCTUnwrap(image.cgImage, "The image has no bitmap")
        try self.init(cgImage)
        scale = CGFloat(width) / image.size.width
    }

    /// An empty bitmap context in this layout, to draw a test image into.
    static func context(width: Int, height: Int) throws -> CGContext {
        try XCTUnwrap(CGContext(
            data: nil,
            width: width,
            height: height,
            bitsPerComponent: 8,
            bytesPerRow: width * 4,
            space: CGColorSpaceCreateDeviceRGB(),
            bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
        ), "Could not create an RGBA bitmap context")
    }

    /// The red, green and blue of the pixel `x` from the left and `y` from the top.
    func rgb(x: Int, y: Int) -> (r: UInt8, g: UInt8, b: UInt8) {
        let index = (y * width + x) * 4
        return (pixels[index], pixels[index + 1], pixels[index + 2])
    }

    /// How many pixels pass `test`, in the columns between the fractions `columns` of the width.
    func count(columns: ClosedRange<Double> = 0...1, where test: (UInt8, UInt8, UInt8) -> Bool) -> Int {
        let first = Int(Double(width) * columns.lowerBound)
        let last = min(width, Int(Double(width) * columns.upperBound))
        var count = 0
        for y in 0..<height {
            for x in first..<last {
                let (r, g, b) = rgb(x: x, y: y)
                if test(r, g, b) { count += 1 }
            }
        }
        return count
    }
}

extension UIViewController {
    /// This controller, or the first of its descendants (depth first, in `children` order) that is a `T`.
    func firstInTree<T: UIViewController>(_ type: T.Type) -> T? {
        if let match = self as? T { return match }
        for child in children {
            if let hit = child.firstInTree(type) { return hit }
        }
        return nil
    }
}

extension UIView {
    /// This view, or the first of its descendants (depth first, in `subviews` order) that is a `T`.
    func firstInTree<T: UIView>(_ type: T.Type) -> T? {
        if let match = self as? T { return match }
        for sub in subviews {
            if let hit = sub.firstInTree(type) { return hit }
        }
        return nil
    }
}
