import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'api.dart';
import 'home.dart';
import 'look.dart';
import 'more.dart';
import 'vpn.dart';

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  SystemChrome.setEnabledSystemUIMode(SystemUiMode.edgeToEdge);
  // Phones stay upright, where the screens are laid out best; tablets and
  // computers turn freely.
  final view = WidgetsBinding.instance.platformDispatcher.views.first;
  if (view.physicalSize.shortestSide / view.devicePixelRatio < 600) {
    await SystemChrome.setPreferredOrientations([DeviceOrientation.portraitUp]);
  }
  final api = await Api.open();
  themeChoice.value = api.theme;
  runApp(FreewardApp(api: api, tunnel: Tunnel()));
}

class FreewardApp extends StatelessWidget {
  const FreewardApp({super.key, required this.api, required this.tunnel});
  final Api api;
  final Tunnel tunnel;

  @override
  Widget build(BuildContext context) {
    return ValueListenableBuilder<String>(
      valueListenable: themeChoice,
      builder: (context, choice, _) => MaterialApp(
        title: 'Freeward',
        debugShowCheckedModeBanner: false,
        theme: themeFor(Brightness.light),
        darkTheme: themeFor(Brightness.dark),
        themeMode: switch (choice) {
          'light' => ThemeMode.light,
          'dark' => ThemeMode.dark,
          _ => ThemeMode.system,
        },
        // Big text stays readable, but not so big that screens break.
        builder: (context, child) {
          final media = MediaQuery.of(context);
          return MediaQuery(
            data: media.copyWith(
              textScaler: media.textScaler.clamp(
                minScaleFactor: 1,
                maxScaleFactor: 1.3,
              ),
            ),
            child: child!,
          );
        },
        home: Shell(api: api, tunnel: tunnel),
      ),
    );
  }
}
