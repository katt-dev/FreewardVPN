import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';

import 'api.dart';
import 'haptics.dart';
import 'look.dart';

/// Moving the subscription to a new phone, in three plain steps. The old
/// phone shows six big digits; the new phone types them in.
Future<void> showMoveOut(BuildContext context, Api api, VoidCallback onMoved) =>
    showModalBottomSheet(
      context: context,
      backgroundColor: Palette.of(context).bg,
      showDragHandle: true,
      isScrollControlled: true,
      builder: (_) => _MoveOut(api: api, onMoved: onMoved),
    );

Future<void> showMoveIn(BuildContext context, Api api, VoidCallback onMoved) =>
    showModalBottomSheet(
      context: context,
      backgroundColor: Palette.of(context).bg,
      showDragHandle: true,
      isScrollControlled: true,
      builder: (_) => _MoveIn(api: api, onMoved: onMoved),
    );

Widget _step(BuildContext context, int n, String text) {
  final p = Palette.of(context);
  return Padding(
    padding: const EdgeInsets.only(bottom: 14),
    child: Row(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Container(
          width: 34,
          height: 34,
          alignment: Alignment.center,
          decoration: BoxDecoration(color: p.fg, shape: BoxShape.circle),
          child: Text(
            '$n',
            style: TextStyle(
              color: p.onFg,
              fontSize: 18,
              fontWeight: FontWeight.w800,
            ),
          ),
        ),
        const SizedBox(width: 14),
        Expanded(
          child: Padding(
            padding: const EdgeInsets.only(top: 4),
            child: Text(text, style: Theme.of(context).textTheme.bodyLarge),
          ),
        ),
      ],
    ),
  );
}

class _MoveOut extends StatefulWidget {
  const _MoveOut({required this.api, required this.onMoved});
  final Api api;
  final VoidCallback onMoved;

  @override
  State<_MoveOut> createState() => _MoveOutState();
}

class _MoveOutState extends State<_MoveOut> {
  String? _code;
  bool _failed = false;
  Timer? _watch;

  @override
  void initState() {
    super.initState();
    _make();
  }

  Future<void> _make() async {
    setState(() => _failed = false);
    try {
      final code = await widget.api.moveCode();
      if (!mounted) return;
      setState(() => _code = code);
      // Once the new phone takes the code, this phone is signed out: then
      // the sheet closes and the app starts over on its own.
      _watch?.cancel();
      _watch = Timer.periodic(const Duration(seconds: 3), (_) async {
        try {
          await widget.api.me();
        } on SignedOut {
          _watch?.cancel();
          if (!mounted) return;
          Buzz.success();
          Navigator.of(context).pop();
          widget.onMoved();
        } catch (_) {}
      });
    } catch (_) {
      if (mounted) setState(() => _failed = true);
    }
  }

  @override
  void dispose() {
    _watch?.cancel();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final p = Palette.of(context);
    final text = Theme.of(context).textTheme;
    final code = _code;
    return SafeArea(
      child: SingleChildScrollView(
        padding: const EdgeInsets.fromLTRB(24, 0, 24, 20),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              tr('Перенос на новый телефон', 'Move to a new phone'),
              style: text.titleLarge,
            ),
            const SizedBox(height: 18),
            _step(
              context,
              1,
              tr(
                'Установите Freeward на новый телефон и откройте его.',
                'Install Freeward on the new phone and open it.',
              ),
            ),
            _step(
              context,
              2,
              tr(
                'Там откройте «Настройки» → «Перенести с другого телефона».',
                'There open «Settings» → «Move from another phone».',
              ),
            ),
            _step(context, 3, tr('Введите этот код:', 'Type in this code:')),
            const SizedBox(height: 6),
            Container(
              width: double.infinity,
              padding: const EdgeInsets.symmetric(vertical: 22),
              decoration: BoxDecoration(
                color: p.surface,
                borderRadius: BorderRadius.circular(24),
              ),
              alignment: Alignment.center,
              child: _failed
                  ? TextButton(
                      onPressed: _make,
                      child: Text(
                        tr(
                          'Нет связи. Нажмите, чтобы повторить',
                          'No internet. Tap to retry',
                        ),
                        style: TextStyle(color: p.bad, fontSize: 17),
                      ),
                    )
                  : code == null
                  ? const SizedBox(
                      height: 58,
                      child: Center(child: CircularProgressIndicator()),
                    )
                  : SelectableText(
                      '${code.substring(0, 3)} ${code.substring(3)}',
                      style: TextStyle(
                        fontSize: 52,
                        fontWeight: FontWeight.w800,
                        letterSpacing: 6,
                        color: p.fg,
                        fontFamily: 'Inter',
                      ),
                    ),
            ),
            const SizedBox(height: 14),
            Text(
              tr(
                'Код действует 15 минут. После переноса подписка будет работать только на новом телефоне.',
                'The code works for 15 minutes. After the move the subscription works only on the new phone.',
              ),
              style: text.bodyMedium,
            ),
          ],
        ),
      ),
    );
  }
}

class _MoveIn extends StatefulWidget {
  const _MoveIn({required this.api, required this.onMoved});
  final Api api;
  final VoidCallback onMoved;

  @override
  State<_MoveIn> createState() => _MoveInState();
}

class _MoveInState extends State<_MoveIn> {
  final _field = TextEditingController();
  bool _busy = false;
  String? _error;

  Future<void> _take() async {
    final code = _field.text.replaceAll(RegExp(r'\D'), '');
    if (code.length != 6) {
      Buzz.deny();
      setState(() => _error = tr('В коде 6 цифр', 'The code has 6 digits'));
      return;
    }
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      if (await widget.api.moveHere(code)) {
        Buzz.success();
        if (!mounted) return;
        Navigator.of(context).pop();
        widget.onMoved();
        return;
      }
      Buzz.deny();
      _error = tr(
        'Код не подошёл. Посмотрите его на старом телефоне ещё раз.',
        'Wrong code. Check it on the old phone again.',
      );
    } catch (_) {
      Buzz.deny();
      _error = tr(
        'Нет связи. Проверьте интернет и нажмите ещё раз.',
        'No internet. Check it and try again.',
      );
    }
    if (mounted) setState(() => _busy = false);
  }

  @override
  void dispose() {
    _field.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final p = Palette.of(context);
    final text = Theme.of(context).textTheme;
    return Padding(
      padding: EdgeInsets.only(bottom: MediaQuery.viewInsetsOf(context).bottom),
      child: SafeArea(
        child: SingleChildScrollView(
          padding: const EdgeInsets.fromLTRB(24, 0, 24, 20),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(
                tr('Перенос с другого телефона', 'Move from another phone'),
                style: text.titleLarge,
              ),
              const SizedBox(height: 18),
              _step(
                context,
                1,
                tr(
                  'На старом телефоне откройте Freeward → «Настройки» → «Перенести на новый телефон».',
                  'On the old phone open Freeward → «Settings» → «Move to a new phone».',
                ),
              ),
              _step(
                context,
                2,
                tr(
                  'Введите сюда код, который он покажет:',
                  'Type in the code it shows:',
                ),
              ),
              const SizedBox(height: 4),
              TextField(
                controller: _field,
                autofocus: true,
                keyboardType: TextInputType.number,
                textAlign: TextAlign.center,
                inputFormatters: [
                  FilteringTextInputFormatter.digitsOnly,
                  LengthLimitingTextInputFormatter(6),
                ],
                onChanged: (v) {
                  Buzz.pick();
                  if (v.length == 6) _take();
                },
                style: TextStyle(
                  fontSize: 44,
                  fontWeight: FontWeight.w800,
                  letterSpacing: 10,
                  color: p.fg,
                  fontFamily: 'Inter',
                ),
                decoration: InputDecoration(
                  hintText: '000000',
                  hintStyle: TextStyle(color: p.soft),
                  filled: true,
                  fillColor: p.surface,
                  border: OutlineInputBorder(
                    borderRadius: BorderRadius.circular(24),
                    borderSide: BorderSide.none,
                  ),
                  contentPadding: const EdgeInsets.symmetric(vertical: 18),
                ),
              ),
              const SizedBox(height: 10),
              if (_error != null)
                Text(_error!, style: text.bodyLarge?.copyWith(color: p.bad)),
              const SizedBox(height: 14),
              Pill(
                tr('Перенести сюда', 'Move here'),
                icon: Icons.download_rounded,
                busy: _busy,
                onTap: _take,
              ),
              const SizedBox(height: 12),
              Text(
                tr(
                  'Подписка со старого телефона появится здесь, а на старом перестанет работать.',
                  'The subscription from the old phone appears here and stops working there.',
                ),
                style: text.bodyMedium,
              ),
            ],
          ),
        ),
      ),
    );
  }
}
