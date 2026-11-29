@TestOn('windows')
library;

import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:freeward/windows_tunnel.dart';

// Runs the bundled Xray core the way the Windows app does, with the server
// replaced by a direct exit, and checks that the internet answers through
// the local proxy. Needs windows/xray (windows/get_xray.sh) and internet.
void main() {
  test('the Xray core serves the local proxy', () async {
    final core = File('windows/xray/xray.exe');
    if (!core.existsSync()) {
      markTestSkipped('run windows/get_xray.sh first');
      return;
    }
    final direct = jsonEncode({
      'outbounds': [
        {'protocol': 'freedom', 'tag': 'direct'},
      ],
    });
    final config = File('${Directory.systemTemp.path}/freeward-test.json');
    config.writeAsStringSync(WindowsTunnel.withLocalProxy(direct));
    final inbounds = (jsonDecode(config.readAsStringSync())['inbounds'] as List)
        .cast<Map>();
    expect(inbounds.map((i) => i['port']), [10809, 10808]);
    expect(inbounds.every((i) => i['listen'] == '127.0.0.1'), isTrue);

    final xray = await Process.start(core.absolute.path, [
      'run',
      '-c',
      config.path,
    ]);
    try {
      expect(await WindowsTunnel.works(), isTrue);
    } finally {
      xray.kill();
      await xray.exitCode;
      config.deleteSync();
    }
  }, timeout: const Timeout(Duration(seconds: 60)));
}
