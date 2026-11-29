import 'dart:async';
import 'dart:convert';
import 'dart:ffi';
import 'dart:io';

import 'vpn.dart';

/// The VPN on Windows. The app runs the Xray core that ships next to it
/// (windows/get_xray.sh) with a local proxy, and points Windows' own proxy
/// setting at it, so browsers and most programs go through Freeward. No
/// administrator rights are needed.
///
/// If the app ever dies with the proxy still set, the next start clears it,
/// so a crash never leaves the computer without internet.
class WindowsTunnel implements Tunnel {
  WindowsTunnel() {
    _cleanUpAfterCrash();
  }

  static const _http = 10809, _socks = 10808;
  static const _address = '127.0.0.1:$_http';
  static const _settings =
      r'HKCU\Software\Microsoft\Windows\CurrentVersion\Internet Settings';

  final _out = StreamController<TunnelStatus>.broadcast();
  Process? _xray;
  DateTime? _since;

  @override
  Stream<TunnelStatus> get status => _out.stream;

  static Directory get _home {
    final base =
        Platform.environment['LOCALAPPDATA'] ?? Directory.systemTemp.path;
    return Directory('$base\\Freeward VPN')..createSync(recursive: true);
  }

  static String get _core =>
      '${File(Platform.resolvedExecutable).parent.path}\\xray\\xray.exe';

  /// The server's settings with a local HTTP proxy (for Windows) and a SOCKS
  /// one (for programs that ask for it) in place of the phone's tunnel.
  static String withLocalProxy(String raw) {
    final config = jsonDecode(raw) as Map<String, dynamic>;
    final sniff = {
      'enabled': true,
      'destOverride': ['http', 'tls', 'quic'],
      'routeOnly': true,
    };
    config['inbounds'] = [
      {
        'tag': 'http-in',
        'protocol': 'http',
        'listen': '127.0.0.1',
        'port': _http,
        'sniffing': sniff,
      },
      {
        'tag': 'socks-in',
        'protocol': 'socks',
        'listen': '127.0.0.1',
        'port': _socks,
        'settings': {'udp': true},
        'sniffing': sniff,
      },
    ];
    config['log'] = {'loglevel': 'warning', 'access': 'none'};
    return jsonEncode(config);
  }

  @override
  Future<void> start(
    Server server, {
    IosMode mode = IosMode.vpn,
    String? config,
  }) async {
    _out.add(const TunnelStatus(Link.connecting, measured: false));
    await _stopCore();
    try {
      final file = File('${_home.path}\\config.json');
      await file.writeAsString(withLocalProxy(config ?? server.config()));
      final core = await Process.start(_core, [
        'run',
        '-c',
        file.path,
      ], workingDirectory: File(_core).parent.path);
      _xray = core;
      core.stdout.drain<void>();
      core.stderr.drain<void>();
      core.exitCode.then((_) {
        if (identical(_xray, core)) {
          _xray = null;
          _setProxy(false);
          _since = null;
          _out.add(const TunnelStatus(Link.off, measured: false));
        }
      });
      if (!await works()) {
        await _stopCore();
        _out.add(
          const TunnelStatus(Link.failed, note: 'no_answer', measured: false),
        );
        return;
      }
      await _setProxy(true);
      _since = DateTime.now();
      _out.add(TunnelStatus(Link.on, since: _since, measured: false));
    } catch (e) {
      await _stopCore();
      _out.add(TunnelStatus(Link.failed, note: '$e', measured: false));
    }
  }

  /// Asks a tiny page through the local proxy, so "on" means the internet
  /// really goes through the server, not just that the core started.
  static Future<bool> works() async {
    final client = HttpClient()..findProxy = (_) => 'PROXY $_address';
    try {
      for (var i = 0; i < 12; i++) {
        try {
          final request = await client
              .getUrl(Uri.parse('http://cp.cloudflare.com/generate_204'))
              .timeout(const Duration(seconds: 4));
          final answer = await request.close().timeout(
            const Duration(seconds: 6),
          );
          await answer.drain<void>();
          if (answer.statusCode == 204 || answer.statusCode == 200) return true;
        } catch (_) {
          await Future<void>.delayed(const Duration(milliseconds: 500));
        }
      }
      return false;
    } finally {
      client.close(force: true);
    }
  }

  @override
  Future<void> stop() async {
    await _setProxy(false);
    await _stopCore();
    _since = null;
    _out.add(const TunnelStatus(Link.off, measured: false));
  }

  Future<void> _stopCore() async {
    final core = _xray;
    _xray = null;
    if (core == null) return;
    core.kill();
    await core.exitCode.timeout(
      const Duration(seconds: 3),
      onTimeout: () => -1,
    );
  }

  /// Points Windows at the local proxy, or takes that back, and tells
  /// running programs at once.
  static Future<void> _setProxy(bool on) async {
    if (on) {
      await Process.run('reg', [
        'add',
        _settings,
        '/v',
        'ProxyServer',
        '/t',
        'REG_SZ',
        '/d',
        _address,
        '/f',
      ]);
      await Process.run('reg', [
        'add',
        _settings,
        '/v',
        'ProxyOverride',
        '/t',
        'REG_SZ',
        '/d',
        '<local>;localhost;127.*;10.*;192.168.*;172.16.*',
        '/f',
      ]);
    }
    await Process.run('reg', [
      'add',
      _settings,
      '/v',
      'ProxyEnable',
      '/t',
      'REG_DWORD',
      '/d',
      on ? '1' : '0',
      '/f',
    ]);
    _announce();
  }

  /// InternetSetOption(SETTINGS_CHANGED) and (REFRESH): without them some
  /// programs keep using the old setting until they restart.
  static void _announce() {
    try {
      final wininet = DynamicLibrary.open('wininet.dll');
      final setOption = wininet
          .lookupFunction<
            Int32 Function(Pointer<Void>, Uint32, Pointer<Void>, Uint32),
            int Function(Pointer<Void>, int, Pointer<Void>, int)
          >('InternetSetOptionW');
      setOption(nullptr, 39, nullptr, 0);
      setOption(nullptr, 37, nullptr, 0);
    } catch (_) {}
  }

  /// After a crash: our proxy setting is still on but nothing serves it, and
  /// an old core may still run. Both are cleared.
  static Future<void> _cleanUpAfterCrash() async {
    try {
      final answer = await Process.run('reg', [
        'query',
        _settings,
        '/v',
        'ProxyServer',
      ]);
      final ours = '${answer.stdout}'.contains(_address);
      if (ours) await _setProxy(false);
      await Process.run('powershell', [
        '-NoProfile',
        '-Command',
        "Get-Process xray -ErrorAction SilentlyContinue | Where-Object { \$_.Path -eq '${_core.replaceAll("'", "''")}' } | Stop-Process -Force",
      ]);
    } catch (_) {}
  }
}
