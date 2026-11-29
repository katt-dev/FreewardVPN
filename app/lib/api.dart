import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:http/http.dart' as http;
import 'package:shared_preferences/shared_preferences.dart';

import 'phone.dart';

/// The bot's own site. The app talks to the same API as the Mini App, but
/// signs in with a token the bot hands out instead of Telegram's launch data.
const base = 'https://sub.freeward.space:2053';

class SignedOut implements Exception {}

class Api {
  Api._(this._prefs);
  final SharedPreferences _prefs;
  final _client = http.Client();

  static Future<Api> open() async =>
      Api._(await SharedPreferences.getInstance());

  String? get token => _prefs.getString('token');
  bool get signedIn => token != null;

  Map<String, String> get _headers => {
    'Authorization': 'app $token',
    'Accept-Language': Platform.localeName.startsWith('ru') ? 'ru' : 'en',
    'Content-Type': 'application/json',
  };

  Future<dynamic> _call(String method, String path, [Object? body]) async {
    final uri = Uri.parse('$base$path');
    final request = http.Request(method, uri)..headers.addAll(_headers);
    if (body != null) request.body = jsonEncode(body);
    final answer = await http.Response.fromStream(
      await _client.send(request).timeout(const Duration(seconds: 15)),
    );
    if (answer.statusCode == 401) {
      await _prefs.remove('token');
      throw SignedOut();
    }
    if (answer.statusCode >= 300)
      throw HttpException('${answer.statusCode}', uri: uri);
    if (answer.body.isEmpty) return null;
    return jsonDecode(utf8.decode(answer.bodyBytes));
  }

  /// Signs in by the phone alone: the first start makes an account, later
  /// starts (even after reinstalling) find the same one.
  Future<void> phoneSignIn() async {
    final answer = await _client
        .post(
          Uri.parse('$base/api/app/device'),
          headers: {'Content-Type': 'application/json'},
          body: jsonEncode({
            'phone': await phoneId(_prefs),
            'device': await phoneName(),
            'lang': Platform.localeName.startsWith('ru') ? 'ru' : 'en',
          }),
        )
        .timeout(const Duration(seconds: 15));
    if (answer.statusCode != 200) throw HttpException('${answer.statusCode}');
    await _prefs.setString('token', jsonDecode(answer.body)['token'] as String);
    await _prefs.setBool('phone_account', true);
  }

  /// The old phone: six digits to type into the new one.
  Future<String> moveCode() async =>
      (await _call('POST', '/api/app/move') as Map<String, dynamic>)['code']
          as String;

  /// The new phone: takes the account the code belongs to. False on a wrong
  /// code; this phone's own account goes to the old phone in exchange.
  Future<bool> moveHere(String code) async {
    try {
      final answer = await _call('POST', '/api/app/move/take', {
        'code': code,
      }) as Map<String, dynamic>;
      await _prefs.setString('token', answer['token'] as String);
      await _prefs.setBool('phone_account', true);
      return true;
    } on HttpException catch (e) {
      if (e.message == '404' || e.message == '429') return false;
      rethrow;
    }
  }

  /// True while the account is the phone's own, not a Telegram one.
  bool get phoneAccount => _prefs.getBool('phone_account') ?? false;

  /// Starts a sign in. The app opens the returned link in Telegram, where the
  /// person confirms, then [waitForLogin] receives the token.
  Future<({String code, String link, String tg})> startLogin(
    String device,
  ) async {
    final answer = await _client
        .post(
          Uri.parse('$base/api/app/login'),
          body: jsonEncode({'device': device}),
        )
        .timeout(const Duration(seconds: 15));
    final data = jsonDecode(answer.body);
    return (
      code: data['code'] as String,
      link: data['link'] as String,
      tg: data['tg'] as String,
    );
  }

  /// Asks every two seconds until the person confirms or the code expires.
  Future<bool> waitForLogin(
    String code, {
    required bool Function() stillWanted,
  }) async {
    final deadline = DateTime.now().add(const Duration(minutes: 10));
    while (stillWanted() && DateTime.now().isBefore(deadline)) {
      try {
        final answer = await _client
            .get(Uri.parse('$base/api/app/login/$code'))
            .timeout(const Duration(seconds: 10));
        if (answer.statusCode == 200) {
          await _prefs.setString(
            'token',
            jsonDecode(answer.body)['token'] as String,
          );
          await _prefs.setBool('phone_account', false);
          return true;
        }
        if (answer.statusCode == 404) return false;
      } catch (_) {
        // A dropped connection is normal while switching apps; keep asking.
      }
      await Future.delayed(const Duration(seconds: 2));
    }
    return false;
  }

  Future<void> logout() async {
    try {
      await _call('POST', '/api/app/logout');
    } catch (_) {}
    await _prefs.remove('token');
    await _prefs.remove('phone_account');
  }

  Future<Me> me() async =>
      Me(await _call('GET', '/api/me') as Map<String, dynamic>);
  Future<Map<String, dynamic>> live() async =>
      await _call('GET', '/api/live') as Map<String, dynamic>;
  Future<Me> trial() async =>
      Me(await _call('POST', '/api/trial') as Map<String, dynamic>);
  Future<Map<String, dynamic>> invoice(String plan, String method) async =>
      await _call('POST', '/api/invoice', {'plan': plan, 'method': method})
          as Map<String, dynamic>;
  Future<Map<String, dynamic>> doctor() async =>
      await _call('GET', '/api/doctor') as Map<String, dynamic>;
  Future<void> device(String action, {String slot = '', String name = ''}) =>
      _call('POST', '/api/device', {
        'action': action,
        'slot': slot,
        'name': name,
      });

  /// The server list behind a subscription link: one share link per line.
  Future<List<String>> servers(String subLink) async {
    final answer = await _client
        .get(
          Uri.parse(subLink),
          headers: {
            'User-Agent': 'FreewardApp/1.0',
            'Accept-Language': _headers['Accept-Language']!,
          },
        )
        .timeout(const Duration(seconds: 15));
    if (answer.statusCode != 200) throw HttpException('${answer.statusCode}');
    var text = answer.body.trim();
    if (!text.contains('://'))
      text = utf8.decode(base64.decode(base64.normalize(text)));
    final lines = text
        .split('\n')
        .map((l) => l.trim())
        .where((l) => l.contains('://'))
        .toList();
    await _prefs.setStringList('servers', lines);
    return lines;
  }

  List<String> get savedServers => _prefs.getStringList('servers') ?? [];

  String? get chosenServer => _prefs.getString('server');
  set chosenServer(String? link) =>
      link == null ? _prefs.remove('server') : _prefs.setString('server', link);

  String get theme => _prefs.getString('theme') ?? 'light';
  set theme(String v) => _prefs.setString('theme', v);

  /// True once if the person switched the VPN off from the Android
  /// notification (StopReceiver.kt writes it, even with the app closed).
  Future<bool> takeUserStopped() async {
    await _prefs.reload();
    final stopped = _prefs.getBool('user_stopped') ?? false;
    if (stopped) await _prefs.remove('user_stopped');
    return stopped;
  }

  /// When the Dynamic Island shows Freeward: always, while connected, or off.
  String get island => _prefs.getString('island') ?? 'always';
  set island(String v) => _prefs.setString('island', v);

  String get iosMode => _prefs.getString('ios_mode') ?? 'vpn';
  set iosMode(String v) => _prefs.setString('ios_mode', v);
}

/// What the bot knows about this person, exactly as the Mini App sees it.
class Me {
  Me(this.raw);
  final Map<String, dynamic> raw;

  String get name => raw['name'] as String? ?? '';
  String get lang => raw['lang'] as String? ?? 'ru';
  bool get active => raw['active'] == true;
  bool get lifetime => raw['lifetime'] == true;
  bool get trial => raw['trial'] == true;
  String get trialText => raw['trial_text'] as String? ?? '';
  String get status => raw['status'] as String? ?? '';
  String get plan => raw['plan'] as String? ?? '';
  String get planCode => raw['plan_code'] as String? ?? '';
  String get until => raw['until'] as String? ?? '';
  String get left => raw['left'] as String? ?? '';
  int get expiresMs => raw['expires_ms'] as int? ?? 0;
  int get percent => raw['percent'] as int? ?? 0;
  bool get soon => raw['soon'] == true;
  bool get paused => raw['paused'] == true;
  String get link => raw['link'] as String? ?? '';
  String get ref => raw['ref'] as String? ?? '';
  int get refPercent => raw['ref_percent'] as int? ?? 0;
  int get refMax => raw['ref_max'] as int? ?? 0;
  int get friends => raw['friends'] as int? ?? 0;
  int get earned => raw['earned'] as int? ?? 0;
  int get balance => raw['balance'] as int? ?? 0;
  int get maxDevices => raw['max_devices'] as int? ?? 0;
  bool get crypto => raw['crypto'] == true;
  bool get ward => raw['ward'] == true;
  bool get card => raw['card'] == true;
  bool get sbp => raw['sbp'] == true;
  String get support => raw['support'] as String? ?? '';
  String get terms => raw['terms'] as String? ?? '';

  List<Map<String, dynamic>> get devices =>
      (raw['devices'] as List? ?? []).cast<Map<String, dynamic>>();
  List<Map<String, dynamic>> get options =>
      (raw['options'] as List? ?? []).cast<Map<String, dynamic>>();
}
