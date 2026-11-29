import ActivityKit
import AppIntents
import Foundation

// Shared by the app and the LiveActivity extension: what the Live Activity
// (Dynamic Island and lock screen) shows, and its buttons.

@available(iOS 16.1, *)
struct FreewardAttributes: ActivityAttributes {
    public struct ContentState: Codable, Hashable {
        var on: Bool
        var connecting: Bool
        var server: String
        var quality: String // the ping, e.g. "48 мс", or "Выключено"
        var level: Int // 0 to 3, kept for later use
        var stopLabel: String
        var nextLabel: String
        var connectLabel: String
    }
}

extension Notification.Name {
    static let freewardStop = Notification.Name("space.freeward.stop")
    static let freewardNext = Notification.Name("space.freeward.next")
    static let freewardConnect = Notification.Name("space.freeward.connect")
}

/// «Disconnect» on the Live Activity. It runs inside the app.
@available(iOS 17.0, *)
struct FreewardStopIntent: LiveActivityIntent {
    static var title: LocalizedStringResource = "Disconnect"

    func perform() async throws -> some IntentResult {
        await MainActor.run { NotificationCenter.default.post(name: .freewardStop, object: nil) }
        return .result()
    }
}

/// «Next server» on the Live Activity. It runs inside the app.
@available(iOS 17.0, *)
struct FreewardNextIntent: LiveActivityIntent {
    static var title: LocalizedStringResource = "Next server"

    func perform() async throws -> some IntentResult {
        await MainActor.run { NotificationCenter.default.post(name: .freewardNext, object: nil) }
        return .result()
    }
}

/// «Connect» on the Live Activity while switched off. It runs inside the app.
@available(iOS 17.0, *)
struct FreewardConnectIntent: LiveActivityIntent {
    static var title: LocalizedStringResource = "Connect"

    func perform() async throws -> some IntentResult {
        await MainActor.run { NotificationCenter.default.post(name: .freewardConnect, object: nil) }
        return .result()
    }
}
