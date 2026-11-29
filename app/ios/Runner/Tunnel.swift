import ActivityKit
import AVFoundation
import Flutter
import Network
import NetworkExtension
import WardCore

/// The iPhone side of lib/vpn.dart.
///
/// VPN mode asks iOS for a Packet Tunnel (PacketTunnel/). iOS only allows it
/// when the app is signed with the Network Extension right; with a free Apple
/// ID (AltStore, SideStore) saving the VPN fails, and Dart then offers:
///
/// Proxy mode: Xray runs inside the app with a local HTTP proxy, a tiny page
/// at 127.0.0.1:10810/proxy.pac tells iOS to use it (set once in Wi-Fi
/// settings), and a silent sound keeps the app awake in the background.
final class FreewardTunnel: NSObject, FlutterStreamHandler {
    static let pacPort: UInt16 = 10810
    static let httpPort = 10809

    private var sink: FlutterEventSink?
    var manager: NETunnelProviderManager?
    private var proxyOn = false
    private var pac: NWListener?
    private var silence: AVAudioPlayer?

    private static var shared: FreewardTunnel? // the channels hold it weakly
    private var notice: FlutterMethodChannel?
    private var activity: Any? // Activity<FreewardAttributes> on iOS 16.2+

    static func register(with messenger: FlutterBinaryMessenger) {
        let tunnel = FreewardTunnel()
        shared = tunnel
        let calls = FlutterMethodChannel(name: "freeward/tunnel", binaryMessenger: messenger)
        calls.setMethodCallHandler(tunnel.handle)
        FlutterEventChannel(name: "freeward/tunnel/status", binaryMessenger: messenger).setStreamHandler(tunnel)

        // The Live Activity: Dart sends the server and time; its buttons come
        // back here as notifications from the intents.
        let notice = FlutterMethodChannel(name: "freeward/notify", binaryMessenger: messenger)
        tunnel.notice = notice
        notice.setMethodCallHandler { call, result in
            let args = call.arguments as? [String: Any] ?? [:]
            switch call.method {
            case "update": tunnel.showActivity(args)
            case "end": tunnel.endActivity()
            default: break
            }
            result(nil)
        }
        NotificationCenter.default.addObserver(forName: .freewardStop, object: nil, queue: .main) { _ in
            // Dart hears the status change and turns the activity into its
            // «Connect» form (or ends it, as the person chose). It is told
            // first that this stop is on purpose, so it does not reconnect.
            tunnel.notice?.invokeMethod("userStop", arguments: nil)
            tunnel.stopProxy()
            tunnel.stopVPN()
            tunnel.statusChanged()
        }
        NotificationCenter.default.addObserver(forName: .freewardNext, object: nil, queue: .main) { _ in
            tunnel.notice?.invokeMethod("next", arguments: nil)
        }
        NotificationCenter.default.addObserver(forName: .freewardConnect, object: nil, queue: .main) { _ in
            tunnel.notice?.invokeMethod("connect", arguments: nil)
        }
    }

    // MARK: Live Activity

    func showActivity(_ args: [String: Any]) {
        guard #available(iOS 16.2, *), ActivityAuthorizationInfo().areActivitiesEnabled else { return }
        let state = FreewardAttributes.ContentState(
            on: args["on"] as? Bool ?? true,
            connecting: args["connecting"] as? Bool ?? false,
            server: args["server"] as? String ?? "Freeward",
            quality: args["quality"] as? String ?? "",
            level: (args["level"] as? NSNumber)?.intValue ?? 0,
            stopLabel: args["stop"] as? String ?? "Disconnect",
            nextLabel: args["next"] as? String ?? "Next server",
            connectLabel: args["connect"] as? String ?? "Connect")
        let content = ActivityContent(state: state, staleDate: nil)
        if let current = activity as? Activity<FreewardAttributes>, current.activityState == .active {
            if current.content.state != state {
                Task { await current.update(content) }
            }
            return
        }
        // The person may have closed it on the lock screen: start a new one.
        activity = try? Activity.request(attributes: FreewardAttributes(), content: content, pushType: nil)
    }

    func endActivity() {
        guard #available(iOS 16.2, *) else { return }
        for running in Activity<FreewardAttributes>.activities {
            Task { await running.end(nil, dismissalPolicy: .immediate) }
        }
        activity = nil
    }

    func onListen(withArguments arguments: Any?, eventSink events: @escaping FlutterEventSink) -> FlutterError? {
        sink = events
        NotificationCenter.default.addObserver(self, selector: #selector(statusChanged), name: .NEVPNStatusDidChange, object: nil)
        NETunnelProviderManager.loadAllFromPreferences { [weak self] managers, _ in
            self?.manager = managers?.first
            self?.statusChanged()
        }
        return nil
    }

    func onCancel(withArguments arguments: Any?) -> FlutterError? {
        sink = nil
        return nil
    }

    private func send(_ state: String, note: String? = nil) {
        var event: [String: Any] = ["state": state]
        if let note = note { event["note"] = note }
        DispatchQueue.main.async { self.sink?(event) }
    }

    @objc func statusChanged() {
        if proxyOn { send("on"); return }
        switch manager?.connection.status ?? .invalid {
        case .connected: send("on")
        case .connecting, .reasserting: send("connecting")
        default: send("off")
        }
    }

    private func handle(_ call: FlutterMethodCall, result: @escaping FlutterResult) {
        let args = call.arguments as? [String: Any] ?? [:]
        switch call.method {
        case "start":
            let config = args["config"] as? String ?? ""
            if (args["mode"] as? String) == "proxy" {
                startProxy(config, result: result)
            } else {
                startVPN(config, result: result)
            }
        case "stop":
            stopProxy()
            stopVPN()
            statusChanged()
            result(nil)
        default:
            result(FlutterMethodNotImplemented)
        }
    }

    // MARK: VPN mode

    private func startVPN(_ config: String, result: @escaping FlutterResult) {
        stopProxy()
        NETunnelProviderManager.loadAllFromPreferences { managers, error in
            let manager = managers?.first ?? NETunnelProviderManager()
            let proto = NETunnelProviderProtocol()
            // AltStore and SideStore rename the app, so the extension's name is
            // always worked out from the app's own.
            proto.providerBundleIdentifier = (Bundle.main.bundleIdentifier ?? "space.freeward.app") + ".PacketTunnel"
            proto.serverAddress = "Freeward"
            proto.providerConfiguration = ["config": config]
            manager.protocolConfiguration = proto
            manager.localizedDescription = "Freeward"
            manager.isEnabled = true
            // Always on: iOS itself keeps the VPN up and brings it back after
            // a drop, a network change or a restart, even with the app closed.
            manager.onDemandRules = [NEOnDemandRuleConnect()]
            manager.isOnDemandEnabled = true
            manager.saveToPreferences { error in
                if let error = error {
                    // No Network Extension right in the signature, or the
                    // person tapped "Don't Allow".
                    result(FlutterError(code: "no_vpn_right", message: error.localizedDescription, details: nil))
                    return
                }
                manager.loadFromPreferences { _ in
                    self.manager = manager
                    do {
                        try manager.connection.startVPNTunnel(options: ["config": config as NSString])
                        result(nil)
                    } catch {
                        result(FlutterError(code: "no_vpn_right", message: error.localizedDescription, details: nil))
                    }
                }
            }
        }
    }

    /// Switches the VPN off on the person's word: always-on is lifted first,
    /// or iOS would bring it straight back.
    func stopVPN() {
        guard let manager = manager else { return }
        if manager.isOnDemandEnabled {
            manager.isOnDemandEnabled = false
            manager.saveToPreferences { _ in manager.connection.stopVPNTunnel() }
        } else {
            manager.connection.stopVPNTunnel()
        }
    }

    // MARK: Proxy mode

    private func startProxy(_ raw: String, result: @escaping FlutterResult) {
        stopVPN()
        var startError: NSError?
        _ = WardcoreStart(Self.withLocalProxy(raw), -1, &startError)
        if let startError = startError {
            result(FlutterError(code: "core", message: startError.localizedDescription, details: nil))
            return
        }
        servePAC()
        keepAwake()
        proxyOn = true
        statusChanged()
        result(nil)
    }

    func stopProxy() {
        guard proxyOn else { return }
        proxyOn = false
        WardcoreStop()
        pac?.cancel()
        pac = nil
        silence?.stop()
        silence = nil
    }

    /// An HTTP proxy for iOS and a SOCKS one for apps that can use it.
    static func withLocalProxy(_ raw: String) -> String {
        guard var config = (try? JSONSerialization.jsonObject(with: Data(raw.utf8))) as? [String: Any] else { return raw }
        let sniff: [String: Any] = ["enabled": true, "destOverride": ["http", "tls", "quic"], "routeOnly": true]
        config["inbounds"] = [
            ["tag": "http-in", "protocol": "http", "listen": "127.0.0.1", "port": httpPort, "sniffing": sniff],
            ["tag": "socks-in", "protocol": "socks", "listen": "127.0.0.1", "port": httpPort - 1,
             "settings": ["udp": true], "sniffing": sniff],
        ]
        config["log"] = ["loglevel": "warning", "access": "none"]
        guard let data = try? JSONSerialization.data(withJSONObject: config) else { return raw }
        return String(decoding: data, as: UTF8.self)
    }

    /// The proxy page. When the app is gone the page is gone too, and iOS
    /// falls back to a direct connection instead of cutting the internet.
    private func servePAC() {
        pac?.cancel()
        let body = """
        function FindProxyForURL(url, host) {
          if (isPlainHostName(host) || host == "127.0.0.1" || host == "localhost") return "DIRECT";
          return "PROXY 127.0.0.1:\(Self.httpPort); DIRECT";
        }
        """
        let reply = Data(("HTTP/1.1 200 OK\r\nContent-Type: application/x-ns-proxy-autoconfig\r\n" +
                          "Content-Length: \(body.utf8.count)\r\nConnection: close\r\n\r\n" + body).utf8)
        let params = NWParameters.tcp
        params.requiredLocalEndpoint = .hostPort(host: "127.0.0.1", port: NWEndpoint.Port(rawValue: Self.pacPort)!)
        guard let listener = try? NWListener(using: params) else { return }
        listener.newConnectionHandler = { connection in
            connection.start(queue: .global())
            connection.receive(minimumIncompleteLength: 1, maximumLength: 4096) { _, _, _, _ in
                connection.send(content: reply, completion: .contentProcessed { _ in connection.cancel() })
            }
        }
        listener.start(queue: .global())
        pac = listener
    }

    /// A silent sound playing on repeat: iOS lets an app that plays audio keep
    /// running in the background, which the proxy needs.
    private func keepAwake() {
        try? AVAudioSession.sharedInstance().setCategory(.playback, options: [.mixWithOthers])
        try? AVAudioSession.sharedInstance().setActive(true)
        silence = try? AVAudioPlayer(data: Self.silentWave())
        silence?.numberOfLoops = -1
        silence?.volume = 0
        silence?.play()
    }

    /// One second of silence as a WAV file, made in memory.
    static func silentWave() -> Data {
        let rate: UInt32 = 8000
        let samples = Data(count: Int(rate))
        var d = Data()
        func put32(_ v: UInt32) { withUnsafeBytes(of: v.littleEndian) { d.append(contentsOf: $0) } }
        func put16(_ v: UInt16) { withUnsafeBytes(of: v.littleEndian) { d.append(contentsOf: $0) } }
        d.append(contentsOf: Array("RIFF".utf8)); put32(36 + UInt32(samples.count))
        d.append(contentsOf: Array("WAVEfmt ".utf8)); put32(16); put16(1); put16(1)
        put32(rate); put32(rate); put16(1); put16(8)
        d.append(contentsOf: Array("data".utf8)); put32(UInt32(samples.count))
        d.append(Data(repeating: 128, count: samples.count)) // 8-bit silence is the middle value
        return d
    }
}
