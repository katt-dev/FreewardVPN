import 'dart:io';
import 'dart:math' as math;

import 'package:flutter/services.dart';
import 'package:shared_preferences/shared_preferences.dart';

const _phone = MethodChannel('freeward/phone');

/// This phone's own id, which ties the Freeward account to the phone. It
/// survives reinstalling the app (see MainActivity.kt and Phone.swift).
Future<String> phoneId(SharedPreferences prefs) async {
  // A computer: Windows' own id for this installation of Windows.
  if (Platform.isWindows) {
    try {
      final answer = await Process.run('reg', [
        'query',
        r'HKLM\SOFTWARE\Microsoft\Cryptography',
        '/v',
        'MachineGuid',
      ]);
      final guid = RegExp(r'[0-9a-fA-F-]{36}')
          .firstMatch('${answer.stdout}')
          ?.group(0);
      if (guid != null) return 'windows:$guid';
    } catch (_) {}
  }
  try {
    final id = await _phone.invokeMethod<String>('id');
    if (id != null && id.length >= 16) return id;
  } catch (_) {}
  // No answer from the phone: an id of our own, kept as long as the app is.
  var own = prefs.getString('own_id');
  if (own == null) {
    final r = math.Random.secure();
    own =
        'app:${List.generate(32, (_) => r.nextInt(16).toRadixString(16)).join()}';
    await prefs.setString('own_id', own);
  }
  return own;
}

/// The phone's name for the account, e.g. "Galaxy S23 Кати" or "iPhone".
Future<String> phoneName() async {
  if (Platform.isWindows) return Platform.localHostname;
  try {
    final name = (await _phone.invokeMethod<String>('name'))?.trim();
    if (name != null && name.isNotEmpty) return name;
  } catch (_) {}
  return Platform.isIOS ? 'iPhone' : 'Android';
}
