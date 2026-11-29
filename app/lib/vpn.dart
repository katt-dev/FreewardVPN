import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:flutter_v2ray_client/flutter_v2ray.dart';

import 'windows_tunnel.dart';

enum Link { off, connecting, on, failed }

/// How the iPhone build carries traffic, see ios/README.md.
///   vpn   - the Packet Tunnel; needs an app signed by a paid Apple ID
///   proxy - Xray inside the app plus the Wi-Fi proxy; works with AltStore
enum IosMode { vpn, proxy }

class TunnelStatus {
  const TunnelStatus(
    this.link, {
    this.up = 0,
    this.down = 0,
    this.since,
    this.note,
    this.measured = true,
  });
  final Link link;
  final int up, down; // bytes per second
  final DateTime? since;
  final String? note; // why it failed, or what the person must do next
  final bool measured; // false where the speed is not known (iPhone, Windows)
}

/// One server from the subscription.
class Server {
  Server(this.share) : parsed = V2ray.parseFromURL(share);
  final String share;
  final V2RayURL parsed;

  String get name => parsed.remark.isEmpty ? parsed.address : parsed.remark;
  String get host => parsed.address;
  int get port => parsed.port;

  /// The full Xray settings for this server. Every app routes everything
  /// through it: the server itself decides what goes where.
  String config() {
    final full =
        jsonDecode(parsed.getFullConfiguration()) as Map<String, dynamic>;
    full['log'] = {'loglevel': 'warning', 'access': 'none'};
    return jsonEncode(full);
  }

  /// Milliseconds to open a connection to the server, or null when it does
  /// not answer. It costs nothing on the server and works without the VPN.
  Future<int?> ping() async {
    final watch = Stopwatch()..start();
    try {
      final socket = await Socket.connect(
        host,
        port,
        timeout: const Duration(seconds: 3),
      );
      socket.destroy();
      return watch.elapsedMilliseconds;
    } catch (_) {
      return null;
    }
  }
}

abstract class Tunnel {
  factory Tunnel() => Platform.isIOS
      ? _IosTunnel()
      : Platform.isWindows
      ? WindowsTunnel()
      : _AndroidTunnel();

  Stream<TunnelStatus> get status;

  /// [config] is the whole Xray configuration (Ward's, see ward.dart);
  /// without it the server's own single-way one is used.
  Future<void> start(
    Server server, {
    IosMode mode = IosMode.vpn,
    String? config,
  });
  Future<void> stop();
}

class _AndroidTunnel implements Tunnel {
  _AndroidTunnel() {
    _v2ray = V2ray(
      onStatusChanged: (s) {
        final state = s.state.toUpperCase();
        final link = state.contains('DISCONNECTED')
            ? Link.off
            : state.contains('CONNECTING')
            ? Link.connecting
            : state.contains('CONNECTED')
            ? Link.on
            : Link.off;
        if (link == Link.on && _since == null) _since = DateTime.now();
        if (link == Link.off) _since = null;
        _out.add(
          TunnelStatus(
            link,
            up: s.uploadSpeed,
            down: s.downloadSpeed,
            since: _since,
          ),
        );
      },
    );
    _ready = _v2ray.initialize(
      notificationIconResourceType: 'drawable',
      notificationIconResourceName: 'ic_stat',
    );
  }

  late final V2ray _v2ray;
  late final Future<void> _ready;
  DateTime? _since;
  final _out = StreamController<TunnelStatus>.broadcast();

  @override
  Stream<TunnelStatus> get status => _out.stream;

  @override
  Future<void> start(
    Server server, {
    IosMode mode = IosMode.vpn,
    String? config,
  }) async {
    await _ready;
    _out.add(const TunnelStatus(Link.connecting));
    if (!await _v2ray.requestPermission()) {
      _out.add(const TunnelStatus(Link.off, note: 'permission'));
      return;
    }
    await _v2ray.startV2Ray(
      remark: 'Freeward',
      config: config ?? server.config(),
      notificationDisconnectButtonName: Platform.localeName.startsWith('ru')
          ? 'ОТКЛЮЧИТЬ'
          : 'DISCONNECT',
    );
  }

  @override
  Future<void> stop() async {
    await _ready;
    await _v2ray.stopV2Ray();
  }
}

/// The iPhone side lives in Swift (ios/Runner/Tunnel.swift and the
/// PacketTunnel extension). It answers over two channels.
class _IosTunnel implements Tunnel {
  _IosTunnel() {
    _events.receiveBroadcastStream().listen((event) {
      final map = Map<String, dynamic>.from(event as Map);
      final link = switch (map['state']) {
        'on' => Link.on,
        'connecting' => Link.connecting,
        'failed' => Link.failed,
        _ => Link.off,
      };
      if (link == Link.on && _since == null) _since = DateTime.now();
      if (link == Link.off) _since = null;
      _out.add(
        TunnelStatus(
          link,
          up: map['up'] as int? ?? 0,
          down: map['down'] as int? ?? 0,
          since: _since,
          note: map['note'] as String?,
          measured: map.containsKey('up'),
        ),
      );
    });
  }

  static const _calls = MethodChannel('freeward/tunnel');
  static const _events = EventChannel('freeward/tunnel/status');
  DateTime? _since;
  final _out = StreamController<TunnelStatus>.broadcast();

  @override
  Stream<TunnelStatus> get status => _out.stream;

  @override
  Future<void> start(
    Server server, {
    IosMode mode = IosMode.vpn,
    String? config,
  }) async {
    _out.add(const TunnelStatus(Link.connecting));
    try {
      await _calls.invokeMethod('start', {
        'config': config ?? server.config(),
        'mode': mode.name,
        'name': server.name,
      });
    } on PlatformException catch (e) {
      // "no_vpn_right": iOS refused the Packet Tunnel, which is what a free
      // Apple ID signature does. The screen then offers the proxy mode.
      _out.add(TunnelStatus(Link.failed, note: e.code));
    }
  }

  @override
  Future<void> stop() => _calls.invokeMethod('stop');
}
