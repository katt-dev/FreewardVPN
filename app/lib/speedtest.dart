import 'dart:async';
import 'dart:io';

/// An honest check of the connection as it is right now, through the VPN:
/// how fast the internet answers, how much it can carry, how steady it is.
/// Every number is measured on this phone, nothing is guessed.
class SpeedResult {
  const SpeedResult({
    required this.pingMs,
    required this.answered,
    required this.tries,
    required this.mbps,
  });
  final int? pingMs; // the median answer time, null if nothing answered
  final int answered, tries; // steadiness: how many of the checks answered
  final double? mbps; // download, megabits a second
}

class SpeedTest {
  SpeedTest._();

  static const _ping = 'http://cp.cloudflare.com/generate_204';
  static const _bytes = 10 * 1000 * 1000;
  static const _download = 'https://speed.cloudflare.com/__down?bytes=$_bytes';

  /// [step] is told what is being measured, for the screen. [local] sends
  /// the checks through the app's own proxy (Windows, iPhone proxy mode),
  /// where the app's own traffic would otherwise skip the VPN.
  static Future<SpeedResult> run(
    void Function(String step) step, {
    bool local = false,
  }) async {
    final client = HttpClient()..connectionTimeout = const Duration(seconds: 6);
    if (local) client.findProxy = (_) => 'PROXY 127.0.0.1:10809';
    try {
      step('ping');
      final times = <int>[];
      const tries = 8;
      for (var i = 0; i < tries; i++) {
        final watch = Stopwatch()..start();
        try {
          final answer = await (await client.getUrl(Uri.parse(_ping)))
              .close()
              .timeout(const Duration(seconds: 6));
          await answer.drain<void>();
          if (answer.statusCode < 400) times.add(watch.elapsedMilliseconds);
        } catch (_) {}
      }
      times.sort();
      step('download');
      double? mbps;
      try {
        final watch = Stopwatch()..start();
        final answer = await (await client.getUrl(Uri.parse(_download)))
            .close()
            .timeout(const Duration(seconds: 10));
        var got = 0;
        await for (final chunk in answer.timeout(const Duration(seconds: 20))) {
          got += chunk.length;
        }
        final seconds = watch.elapsedMicroseconds / 1e6;
        if (got > 0 && seconds > 0) mbps = got * 8 / seconds / 1e6;
      } catch (_) {}
      return SpeedResult(
        pingMs: times.isEmpty ? null : times[times.length ~/ 2],
        answered: times.length,
        tries: tries,
        mbps: mbps,
      );
    } finally {
      client.close(force: true);
    }
  }
}
