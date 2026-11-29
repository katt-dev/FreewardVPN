import CoreMotion
import Flutter
import Security
import UIKit

/// The phone's id and which way is down, for lib/phone.dart.
///
/// iOS gives apps no fixed hardware id, so the app makes a random one once
/// and keeps it in the Keychain, which survives deleting and reinstalling the
/// app and never leaves this phone (no iCloud, no backups).
final class FreewardPhone: NSObject, FlutterStreamHandler {
    private static var shared: FreewardPhone? // the channels hold it weakly
    private let motion = CMMotionManager()

    static func register(with messenger: FlutterBinaryMessenger) {
        let phone = FreewardPhone()
        shared = phone
        FlutterMethodChannel(name: "freeward/phone", binaryMessenger: messenger).setMethodCallHandler { call, result in
            switch call.method {
            case "id": result(phone.id().map { "ios:" + $0 })
            // Recent iOS hands apps only "iPhone" here, never the owner's name.
            case "name": result(UIDevice.current.name)
            default: result(FlutterMethodNotImplemented)
            }
        }
        FlutterEventChannel(name: "freeward/tilt", binaryMessenger: messenger).setStreamHandler(phone)
    }

    private let query: [String: Any] = [
        kSecClass as String: kSecClassGenericPassword,
        kSecAttrService as String: "space.freeward.phone",
        kSecAttrAccount as String: "id",
    ]

    func id() -> String? {
        var found: AnyObject?
        var ask = query
        ask[kSecReturnData as String] = true
        if SecItemCopyMatching(ask as CFDictionary, &found) == errSecSuccess,
           let data = found as? Data, let text = String(data: data, encoding: .utf8), !text.isEmpty {
            return text
        }
        let made = UUID().uuidString + UUID().uuidString
        var add = query
        add[kSecValueData as String] = Data(made.utf8)
        add[kSecAttrAccessible as String] = kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly
        return SecItemAdd(add as CFDictionary, nil) == errSecSuccess ? made : nil
    }

    func onListen(withArguments arguments: Any?, eventSink events: @escaping FlutterEventSink) -> FlutterError? {
        guard motion.isDeviceMotionAvailable else { return nil }
        motion.deviceMotionUpdateInterval = 1.0 / 30.0
        motion.startDeviceMotionUpdates(to: .main) { data, _ in
            guard let g = data?.gravity else { return }
            events([g.x, g.y])
        }
        return nil
    }

    func onCancel(withArguments arguments: Any?) -> FlutterError? {
        motion.stopDeviceMotionUpdates()
        return nil
    }
}
