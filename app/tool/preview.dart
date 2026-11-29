// A test page for the substance, to look at every mood side by side in a
// browser: flutter build web -t tool/preview.dart
import 'package:flutter/material.dart';

import '../lib/substance.dart';

void main() => runApp(const MaterialApp(debugShowCheckedModeBanner: false, home: Preview()));

class Preview extends StatelessWidget {
  const Preview({super.key});

  @override
  Widget build(BuildContext context) {
    const cells = [
      ('boot', Mood.boot, 0.0),
      ('off', Mood.off, 0.0),
      ('connecting', Mood.connecting, 0.0),
      ('on, quiet', Mood.on, 0.0),
      ('on, busy', Mood.on, 1.0),
      ('failed', Mood.failed, 0.0),
    ];
    final light = Uri.base.queryParameters['light'] == '1';
    final bg = light ? Colors.white : const Color(0xFF0E0E10);
    final ink = light ? const Color(0xFF0E0E10) : Colors.white;
    return Scaffold(
      backgroundColor: bg,
      body: Stack(children: [
        Positioned.fill(child: Lava(color: light ? const Color(0xFFF4F4F6) : const Color(0xFF18181C))),
        Wrap(children: [
          for (final c in cells)
            Column(mainAxisSize: MainAxisSize.min, children: [
              Substance(mood: c.$2, ink: ink, size: 260, load: c.$3),
              Text(c.$1, style: TextStyle(color: ink, fontSize: 16)),
            ]),
        ]),
      ]),
    );
  }
}
