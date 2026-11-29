import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:url_launcher/url_launcher.dart';

import 'api.dart';
import 'look.dart';
import 'phone.dart';
import 'substance.dart';

/// Sign in with one button: the bot asks "is this you?" and the app is in.
class LoginScreen extends StatefulWidget {
  const LoginScreen({super.key, required this.api, required this.onDone});
  final Api api;
  final VoidCallback onDone;

  @override
  State<LoginScreen> createState() => _LoginScreenState();
}

class _LoginScreenState extends State<LoginScreen> {
  bool _waiting = false;
  String? _error;
  String? _link;

  Future<void> _start() async {
    HapticFeedback.mediumImpact();
    setState(() {
      _waiting = true;
      _error = null;
    });
    try {
      final login = await widget.api.startLogin(await phoneName());
      _link = login.link;
      // The Telegram app opens straight away; the web link is the fallback.
      if (!await launchUrl(
        Uri.parse(login.tg),
        mode: LaunchMode.externalApplication,
      )) {
        await launchUrl(
          Uri.parse(login.link),
          mode: LaunchMode.externalApplication,
        );
      }
      final ok = await widget.api.waitForLogin(
        login.code,
        stillWanted: () => mounted && _waiting,
      );
      if (!mounted) return;
      if (ok) {
        HapticFeedback.heavyImpact();
        widget.onDone();
      } else if (_waiting) {
        setState(() {
          _waiting = false;
          _error = tr(
            'Время вышло. Нажмите «Войти» ещё раз.',
            'Time is up. Press «Sign in» again.',
          );
        });
      }
    } catch (_) {
      if (mounted) {
        setState(() {
          _waiting = false;
          _error = tr(
            'Нет связи с Freeward. Проверьте интернет.',
            'Cannot reach Freeward. Check the internet.',
          );
        });
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final p = Palette.of(context);
    final width = MediaQuery.sizeOf(context).width;
    return Scaffold(
      appBar: AppBar(
        backgroundColor: Colors.transparent,
        elevation: 0,
        foregroundColor: p.fg,
      ),
      body: SafeArea(
        child: Padding(
          padding: const EdgeInsets.symmetric(horizontal: 24),
          child: Column(
            children: [
              const Spacer(),
              Substance(
                mood: _waiting ? Mood.connecting : Mood.off,
                ink: p.fg,
                size: width * 0.7,
              ),
              const SizedBox(height: 12),
              Rise(
                order: 1,
                child: Text(
                  'Freeward',
                  style: Theme.of(context).textTheme.displaySmall,
                ),
              ),
              const SizedBox(height: 10),
              Rise(
                order: 2,
                child: Text(
                  tr(
                    'Войдите, если уже покупали подписку в Telegram-боте. Она появится здесь.',
                    'Sign in if you already bought a subscription in the Telegram bot. It will show up here.',
                  ),
                  textAlign: TextAlign.center,
                  style: Theme.of(context).textTheme.bodyLarge
                      ?.copyWith(color: p.muted),
                ),
              ),
              const Spacer(),
              AnimatedSwitcher(
                duration: const Duration(milliseconds: 300),
                child: Text(
                  _error ??
                      (_waiting
                          ? tr(
                              'Подтвердите вход в Telegram и вернитесь сюда',
                              'Confirm in Telegram and come back here',
                            )
                          : ''),
                  key: ValueKey('$_error$_waiting'),
                  textAlign: TextAlign.center,
                  style: TextStyle(color: _error != null ? p.bad : p.muted),
                ),
              ),
              const SizedBox(height: 16),
              Rise(
                order: 3,
                child: Pill(
                  _waiting
                      ? tr('Открыть Telegram снова', 'Open Telegram again')
                      : tr('Войти через Telegram', 'Sign in with Telegram'),
                  icon: Icons.send_rounded,
                  onTap: _waiting && _link != null
                      ? () => launchUrl(
                          Uri.parse(_link!),
                          mode: LaunchMode.externalApplication,
                        )
                      : _start,
                ),
              ),
              if (_waiting)
                TextButton(
                  onPressed: () => setState(() => _waiting = false),
                  child: Text(
                    tr('Отмена', 'Cancel'),
                    style: TextStyle(color: p.muted),
                  ),
                ),
              const SizedBox(height: 24),
            ],
          ),
        ),
      ),
    );
  }
}
