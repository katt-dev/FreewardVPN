import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:freeward/vpn.dart';
import 'package:freeward/ward.dart';

// Ward's configuration, and (with WARD_SUB pointing at a subscription and
// windows/xray present) a live check that a broken way is left behind.
void main() {
  const a =
      'vless://00000000-0000-0000-0000-000000000000@1.2.3.4:443?type=tcp&security=reality&sni=ya.ru&pbk=oAMQMoJDcL5KKrAciLRNdK3E1eDfTLTH4O0gYeChiCU&sid=6f&fp=firefox&flow=xtls-rprx-vision#A';
  const b =
      'vless://00000000-0000-0000-0000-000000000000@1.2.3.4:8443?type=tcp&security=reality&sni=ya.ru&pbk=oAMQMoJDcL5KKrAciLRNdK3E1eDfTLTH4O0gYeChiCU&sid=6f&fp=firefox&flow=xtls-rprx-vision#B';

  test('every server is a way, the chosen one first, behind one balancer', () {
    final config = jsonDecode(
      Ward.config([Server(a), Server(b)], first: Server(b)),
    ) as Map;
    final outs = (config['outbounds'] as List).cast<Map>();
    expect(outs.map((o) => o['tag']), [
      for (final i in [0, 1])
        for (final j in [0, 1, 2, 3]) 'ward-$i-$j',
      'direct',
      'block',
    ]);
    expect(outs[0]['streamSettings']['realitySettings']['serverName'], 'ya.ru');
    // The known-good look first, then the spares, Chrome among them.
    expect(
      outs
          .take(4)
          .map((o) => o['streamSettings']['realitySettings']['fingerprint']),
      ['chrome', 'firefox', 'safari', 'edge'],
    );
    expect(jsonEncode(outs[0]).contains('8443'), isTrue);
    final routing = config['routing'] as Map;
    expect(routing['domainStrategy'], 'AsIs');
    expect(
      routing['balancers'][0]['fallbackTag'],
      'ward-0-1',
    ); // firefox, the server's own look
    expect(routing['rules'][0]['balancerTag'], 'ward');
  });

  test('a way the network blocks is left behind by itself', () async {
    final path = Platform.environment['WARD_SUB'];
    final core = File('windows/xray/xray.exe');
    if (path == null || !core.existsSync()) {
      markTestSkipped('set WARD_SUB and run windows/get_xray.sh');
      return;
    }
    final lines = File(path)
        .readAsLinesSync()
        .where((l) => l.contains('://'))
        .toList();
    // The first way points at a closed port, as if the network blocked it.
    final broken = Server(lines.first.replaceFirst(RegExp(r':\d+\?'), ':9?'));
    final config = jsonDecode(
      Ward.config([broken, ...lines.map(Server.new)], first: broken),
    ) as Map;
    config['inbounds'] = [
      {
        'tag': 'http-in',
        'protocol': 'http',
        'listen': '127.0.0.1',
        'port': 18809,
      },
    ];
    final file = File('${Directory.systemTemp.path}/ward-test.json')
      ..writeAsStringSync(jsonEncode(config));
    final xray = await Process.start(core.absolute.path, [
      'run',
      '-c',
      file.path,
    ]);
    final log = StringBuffer();
    xray.stdout.transform(utf8.decoder).listen(log.write);
    xray.stderr.transform(utf8.decoder).listen(log.write);
    final watch = Stopwatch()..start();
    final client = HttpClient()..findProxy = (_) => 'PROXY 127.0.0.1:18809';
    Duration? firstOk;
    var ok = 0;
    try {
      for (var i = 0; i < 30; i++) {
        try {
          final r = await (await client.getUrl(
            Uri.parse('http://cp.cloudflare.com/generate_204'),
          )).close().timeout(const Duration(seconds: 3));
          await r.drain<void>();
          if (r.statusCode == 204) {
            ok++;
            firstOk ??= watch.elapsed;
          }
        } catch (_) {}
        await Future<void>.delayed(const Duration(milliseconds: 500));
      }
    } finally {
      client.close(force: true);
      xray.kill();
      await xray.exitCode;
    }
    // ignore: avoid_print
    print(
      'WARD first answer after ${firstOk?.inMilliseconds} ms, $ok of 30 answered',
    );
    if (firstOk == null) {
      // ignore: avoid_print
      print(log);
    }
    expect(firstOk, isNotNull);
  }, timeout: const Timeout(Duration(minutes: 4)));
}
