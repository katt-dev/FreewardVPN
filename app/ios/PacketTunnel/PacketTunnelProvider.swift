import NetworkExtension
import WardCore

/// The VPN itself. iOS starts this small program separately from the app when
/// the person taps the sign; it owns the system tunnel and hands it to Xray.
/// It only runs when the app is signed with the Network Extension right,
/// which a free Apple ID does not give (see ios/README.md).
class PacketTunnelProvider: NEPacketTunnelProvider {
    override func startTunnel(options: [String: NSObject]?, completionHandler: @escaping (Error?) -> Void) {
        let saved = (protocolConfiguration as? NETunnelProviderProtocol)?.providerConfiguration?["config"] as? String
        guard let raw = (options?["config"] as? String) ?? saved else {
            completionHandler(fail("no settings"))
            return
        }

        // Everything goes into the tunnel; the server decides what goes where.
        let settings = NEPacketTunnelNetworkSettings(tunnelRemoteAddress: "127.0.0.1")
        let v4 = NEIPv4Settings(addresses: ["172.19.0.1"], subnetMasks: ["255.255.255.252"])
        v4.includedRoutes = [NEIPv4Route.default()]
        settings.ipv4Settings = v4
        let v6 = NEIPv6Settings(addresses: ["fdfe:dcba:9876::1"], networkPrefixLengths: [126])
        v6.includedRoutes = [NEIPv6Route.default()]
        settings.ipv6Settings = v6
        settings.dnsSettings = NEDNSSettings(servers: ["1.1.1.1", "8.8.8.8"])
        settings.mtu = 1500

        setTunnelNetworkSettings(settings) { error in
            if let error = error {
                completionHandler(error)
                return
            }
            guard let fd = Self.tunnelDescriptor() else {
                completionHandler(fail("no system tunnel"))
                return
            }
            var startError: NSError?
            _ = WardcoreStart(Self.withTunnel(raw), Int(fd), &startError)
            completionHandler(startError)
        }
    }

    override func stopTunnel(with reason: NEProviderStopReason, completionHandler: @escaping () -> Void) {
        WardcoreStop()
        completionHandler()
    }

    /// The tunnel's file descriptor, found the way Xray's iOS notes describe:
    /// the one socket whose interface name starts with "utun".
    static func tunnelDescriptor() -> Int32? {
        var name = [CChar](repeating: 0, count: Int(IFNAMSIZ))
        let prefix = Array("utun".utf8CString.dropLast())
        return (0...1024).first { (fd: Int32) -> Bool in
            var length = socklen_t(name.count)
            return getsockopt(fd, 2, 2, &name, &length) == 0 && name.starts(with: prefix)
        }
    }

    /// Replaces the app's local inbound with the system tunnel. Sniffing reads
    /// site names from the traffic so the server can route by name.
    static func withTunnel(_ raw: String) -> String {
        guard var config = (try? JSONSerialization.jsonObject(with: Data(raw.utf8))) as? [String: Any] else { return raw }
        config["inbounds"] = [[
            "tag": "tun-in",
            "protocol": "tun",
            "settings": ["name": "utun", "mtu": 1500],
            "sniffing": ["enabled": true, "destOverride": ["http", "tls", "quic"], "routeOnly": true],
        ]]
        config["log"] = ["loglevel": "warning", "access": "none"]
        guard let data = try? JSONSerialization.data(withJSONObject: config) else { return raw }
        return String(decoding: data, as: UTF8.self)
    }
}

private func fail(_ text: String) -> NSError {
    NSError(domain: "space.freeward.tunnel", code: 1, userInfo: [NSLocalizedDescriptionKey: text])
}
