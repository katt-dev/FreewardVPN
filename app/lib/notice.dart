import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart';

import 'look.dart';

/// The connection outside the app: the notification on Android and the
/// Live Activity (Dynamic Island and lock screen) on the iPhone. They show
/// the server and the quality of the internet right now, with buttons:
/// disconnect and next server, or connect while switched off.
class Notice {
  Notice._();

  static const _channel = MethodChannel('freeward/notify');
  static DateTime _sent = DateTime.fromMillisecondsSinceEpoch(0);
  static String _last = '';

  static bool get _phone =>
      !kIsWeb &&
      (defaultTargetPlatform == TargetPlatform.android ||
          defaultTargetPlatform == TargetPlatform.iOS);
  static bool get _iphone =>
      !kIsWeb && defaultTargetPlatform == TargetPlatform.iOS;

  /// Buttons tapped outside the app come back here: "next" or "connect".
  static void onAction({
    required Future<void> Function() next,
    required Future<void> Function() connect,
    required void Function() userStop,
  }) {
    if (!_phone) return;
    _channel.setMethodCallHandler((call) async {
      if (call.method == 'next') await next();
      if (call.method == 'connect') await connect();
      if (call.method == 'userStop') userStop();
    });
  }

  /// Connected: the server, the quality, and on Android the speed too.
  static Future<void> show({
    required String server,
    required String quality,
    required int level,
    required String speed,
  }) async {
    if (!_phone) return;
    await _send(
      on: true,
      connecting: false,
      server: server,
      quality: quality,
      level: level,
      speed: speed,
    );
  }

  /// Switched off but kept on the iPhone, offering to connect again.
  static Future<void> showOff() async {
    if (!_iphone) return;
    await _send(
      on: false,
      connecting: false,
      server: '',
      quality: tr('Выключено', 'Off'),
      level: 0,
      speed: '',
    );
  }

  /// Connecting, for the moment between the tap and «on».
  static Future<void> showConnecting(String server) async {
    if (!_iphone) return;
    await _send(
      on: false,
      connecting: true,
      server: server,
      quality: tr('Подключение…', 'Connecting…'),
      level: 0,
      speed: '',
    );
  }

  static Future<void> _send({
    required bool on,
    required bool connecting,
    required String server,
    required String quality,
    required int level,
    required String speed,
  }) async {
    final now = DateTime.now();
    final key = '$on|$connecting|$server|$quality';
    // Android: every two seconds, for the speed. iPhone: only when what it
    // shows changes, which also keeps within the limits iOS sets.
    final wait = _iphone
        ? const Duration(minutes: 5)
        : const Duration(seconds: 2);
    if (key == _last && now.difference(_sent) < wait) return;
    _last = key;
    _sent = now;
    try {
      await _channel.invokeMethod('update', {
        'on': on,
        'connecting': connecting,
        'title': 'Freeward VPN · $server',
        'text': speed.isEmpty ? quality : '$quality · $speed',
        'server': server,
        'quality': quality,
        'level': level,
        'stop': tr('Отключить', 'Disconnect'),
        'next': tr('Сменить', 'Switch'),
        'connect': tr('Подключить', 'Connect'),
      });
    } catch (_) {}
  }

  /// Takes it away.
  static Future<void> end() async {
    _last = '';
    if (!_phone) return;
    try {
      await _channel.invokeMethod('end');
    } catch (_) {}
  }
}
