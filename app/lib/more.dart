import 'package:flutter/foundation.dart';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:package_info_plus/package_info_plus.dart';
import 'package:url_launcher/url_launcher.dart';

import 'api.dart';
import 'haptics.dart';
import 'look.dart';
import 'login.dart';
import 'move.dart';
import 'notice.dart';
import 'speedtest.dart';

Future<void> _open(String url) =>
    launchUrl(Uri.parse(url), mode: LaunchMode.externalApplication);

Widget _heading(BuildContext context, String title, [String? sub]) => Padding(
  padding: const EdgeInsets.only(bottom: 16),
  child: Column(
    crossAxisAlignment: CrossAxisAlignment.start,
    children: [
      Text(title, style: Theme.of(context).textTheme.displaySmall),
      if (sub != null) ...[
        const SizedBox(height: 6),
        Text(
          sub,
          style: Theme.of(context).textTheme.bodyLarge
              ?.copyWith(color: Palette.of(context).muted),
        ),
      ],
    ],
  ),
);

/// The plan builder: how long, how many devices, which servers. The same
/// three choices as the bot, and the price adds up as you tap.
class PlansTab extends StatefulWidget {
  const PlansTab({
    super.key,
    required this.api,
    required this.me,
    required this.refresh,
  });
  final Api api;
  final Me? me;
  final Future<void> Function() refresh;

  @override
  State<PlansTab> createState() => _PlansTabState();
}

class _PlansTabState extends State<PlansTab> {
  String? _duration, _users, _servers;
  bool _busy = false;

  Map<String, dynamic>? _option(String? letter) {
    for (final o in widget.me?.options ?? <Map<String, dynamic>>[]) {
      if (o['letter'] == letter) return o;
    }
    return null;
  }

  /// The cheapest choice, which costs nothing extra: the starting point for
  /// devices and servers, so nothing is ever added without a tap.
  String? get _base => widget.me?.options.isNotEmpty == true
      ? widget.me!.options.first['letter'] as String
      : null;
  String? get _usersPicked => _users ?? _base;
  String? get _serversPicked => _servers ?? _base;

  /// Rubles a month, exactly as the server adds it up.
  int get _monthly =>
      (_option(_duration)?['price'] as int? ?? 0) +
      (_option(_usersPicked)?['user_add'] as int? ?? 0) +
      (_option(_serversPicked)?['server_add'] as int? ?? 0);

  int get _months => _option(_duration)?['months'] as int? ?? 1;

  /// The whole period, the same number the server charges.
  int get _price => _monthly * _months;

  /// What is left to pay after the balance from friends.
  int get _due => (_price - (widget.me?.balance ?? 0)).clamp(0, _price);

  Future<void> _buy(String method) async {
    if (_duration == null) return;
    HapticFeedback.mediumImpact();
    setState(() => _busy = true);
    try {
      final answer = await widget.api.invoice(
        '$_duration$_usersPicked$_serversPicked',
        method,
      );
      final link = (answer['link'] ?? answer['page']) as String?;
      if (answer['done'] == true) {
        await widget.refresh();
      } else if (link != null) {
        await _open(link);
      }
    } catch (_) {
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(
            content: Text(
              tr(
                'Не получилось. Попробуйте ещё раз.',
                'That failed. Try again.',
              ),
            ),
          ),
        );
      }
    } finally {
      if (mounted) setState(() => _busy = false);
    }
  }

  Widget _choices(
    String title,
    String field,
    String? picked,
    ValueChanged<String> pick,
    String Function(Map<String, dynamic>) label,
    String Function(Map<String, dynamic>) extra,
  ) {
    final p = Palette.of(context);
    final options = (widget.me?.options ?? [])
        .where((o) => field != 'servers' || o['on_sale'] != false)
        .toList();
    return Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        Text(title, style: Theme.of(context).textTheme.titleMedium),
        const SizedBox(height: 10),
        Wrap(
          spacing: 8,
          runSpacing: 8,
          children: [
            for (final o in options)
              GestureDetector(
                onTap: () {
                  HapticFeedback.selectionClick();
                  pick(o['letter'] as String);
                },
                child: AnimatedContainer(
                  duration: const Duration(milliseconds: 260),
                  curve: Curves.easeOutCubic,
                  padding: const EdgeInsets.symmetric(
                    horizontal: 16,
                    vertical: 12,
                  ),
                  decoration: BoxDecoration(
                    color: picked == o['letter'] ? p.fg : p.surface,
                    borderRadius: BorderRadius.circular(18),
                  ),
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    children: [
                      Text(
                        label(o),
                        style: TextStyle(
                          fontWeight: FontWeight.w600,
                          color: picked == o['letter'] ? p.onFg : p.fg,
                          fontFamily: 'Inter',
                        ),
                      ),
                      Text(
                        extra(o),
                        style: TextStyle(
                          fontSize: 12,
                          color: picked == o['letter']
                              ? p.onFg.withValues(alpha: .7)
                              : p.muted,
                        ),
                      ),
                    ],
                  ),
                ),
              ),
          ],
        ),
        const SizedBox(height: 22),
      ],
    );
  }

  @override
  Widget build(BuildContext context) {
    final me = widget.me;
    final p = Palette.of(context);
    if (me == null) return const Center(child: CircularProgressIndicator());
    _duration ??= me.options.isNotEmpty
        ? me.options.first['letter'] as String
        : null;
    final until = _option(_duration)?['until'] as String? ?? '';
    return SafeArea(
      bottom: false,
      child: ListView(
        padding: const EdgeInsets.fromLTRB(20, 16, 20, 120),
        children: [
          Rise(
            child: _heading(
              context,
              tr('Тариф', 'Plan'),
              me.active ? me.status : null,
            ),
          ),
          Rise(
            order: 1,
            child: _choices(
              tr('Срок', 'Length'),
              'duration',
              _duration,
              (v) => setState(() => _duration = v),
              (o) => o['term'] as String,
              (o) => tr('${o['price']} ₽/мес', '${o['price']} ₽/mo'),
            ),
          ),
          Rise(
            order: 2,
            child: _choices(
              tr('Устройства', 'Devices'),
              'users',
              _usersPicked,
              (v) => setState(() => _users = v),
              (o) => o['users'] as String,
              (o) => (o['user_add'] as int? ?? 0) == 0
                  ? tr('включено', 'included')
                  : tr('+${o['user_add']} ₽/мес', '+${o['user_add']} ₽/mo'),
            ),
          ),
          Rise(
            order: 3,
            child: _choices(
              tr('Серверы', 'Servers'),
              'servers',
              _serversPicked,
              (v) => setState(() => _servers = v),
              (o) => o['servers'] as String,
              (o) => (o['server_add'] as int? ?? 0) == 0
                  ? tr('включено', 'included')
                  : tr('+${o['server_add']} ₽/мес', '+${o['server_add']} ₽/mo'),
            ),
          ),
          Rise(
            order: 4,
            child: Card2(
              child: Row(
                children: [
                  Expanded(
                    child: Column(
                      crossAxisAlignment: CrossAxisAlignment.start,
                      children: [
                        Text(
                          tr('К оплате', 'To pay'),
                          style: Theme.of(context).textTheme.bodyMedium,
                        ),
                        TweenAnimationBuilder<double>(
                          tween: Tween(end: _due.toDouble()),
                          duration: const Duration(milliseconds: 500),
                          curve: Curves.easeOutCubic,
                          builder: (_, v, __) => Text(
                            '${v.round()} ₽',
                            style: Theme.of(context).textTheme.displaySmall,
                          ),
                        ),
                        // How the sum is made, so nobody is surprised.
                        Text(
                          _months > 1
                              ? tr(
                                  '$_monthly ₽/мес × $_months мес',
                                  '$_monthly ₽/mo × $_months mo',
                                )
                              : tr(
                                  '$_monthly ₽ за месяц',
                                  '$_monthly ₽ for a month',
                                ),
                          style: TextStyle(color: p.muted),
                        ),
                        if ((widget.me?.balance ?? 0) > 0 && _due < _price)
                          Text(
                            tr(
                              'Минус ${_price - _due} ₽ с баланса',
                              'Minus ${_price - _due} ₽ from your balance',
                            ),
                            style: TextStyle(color: p.muted),
                          ),
                        if (until.isNotEmpty)
                          Text(
                            tr(
                              'Будет работать до $until',
                              'Works until $until',
                            ),
                            style: TextStyle(color: p.muted),
                          ),
                      ],
                    ),
                  ),
                ],
              ),
            ),
          ),
          const SizedBox(height: 14),
          if (me.ward || me.card || me.sbp)
            Pill(
              tr('Оплатить картой', 'Pay by card'),
              icon: Icons.credit_card_rounded,
              busy: _busy,
              onTap: () => _buy(
                me.sbp
                    ? 'sbp'
                    : me.card
                    ? 'card'
                    : 'ward',
              ),
            ),
          const SizedBox(height: 10),
          Pill(
            tr('Оплатить звёздами Telegram', 'Pay with Telegram Stars'),
            icon: Icons.star_rounded,
            primary: !(me.ward || me.card || me.sbp),
            busy: _busy,
            onTap: () => _buy('stars'),
          ),
          if (me.crypto) ...[
            const SizedBox(height: 10),
            Pill(
              tr('Криптовалютой', 'With crypto'),
              icon: Icons.currency_bitcoin_rounded,
              primary: false,
              busy: _busy,
              onTap: () => _buy('crypto'),
            ),
          ],
          const SizedBox(height: 12),
          Text(
            tr(
              'Оплата откроется в Telegram или в банке. После оплаты вернитесь сюда и потяните экран вниз.',
              'Payment opens in Telegram or your bank. After paying, come back and pull the screen down.',
            ),
            textAlign: TextAlign.center,
            style: Theme.of(context).textTheme.bodyMedium,
          ),
        ],
      ),
    );
  }
}

class FriendsTab extends StatelessWidget {
  const FriendsTab({super.key, required this.me});
  final Me? me;

  @override
  Widget build(BuildContext context) {
    final me = this.me;
    final p = Palette.of(context);
    final text = Theme.of(context).textTheme;
    if (me == null) return const Center(child: CircularProgressIndicator());
    Widget stat(String n, String label, int order) => Expanded(
      child: Rise(
        order: order,
        child: Card2(
          child: Column(
            children: [
              TweenAnimationBuilder<double>(
                tween: Tween(begin: 0, end: double.tryParse(n) ?? 0),
                duration: const Duration(milliseconds: 900),
                curve: Curves.easeOutCubic,
                builder: (_, v, __) =>
                    Text('${v.round()}', style: text.displaySmall),
              ),
              Text(label, style: text.bodyMedium),
            ],
          ),
        ),
      ),
    );
    return SafeArea(
      bottom: false,
      child: ListView(
        padding: const EdgeInsets.fromLTRB(20, 16, 20, 120),
        children: [
          Rise(
            child: _heading(
              context,
              tr('Друзья', 'Friends'),
              tr(
                'Друг получает бонус, а вы ${me.refPercent}% от его первой оплаты, до ${me.refMax} ₽.',
                'Your friend gets a bonus and you get ${me.refPercent}% of their first payment, up to ${me.refMax} ₽.',
              ),
            ),
          ),
          Row(
            children: [
              stat('${me.friends}', tr('пришло', 'joined'), 1),
              const SizedBox(width: 10),
              stat('${me.earned}', tr('₽ заработано', '₽ earned'), 2),
              const SizedBox(width: 10),
              stat('${me.balance}', tr('₽ на балансе', '₽ balance'), 3),
            ],
          ),
          const SizedBox(height: 16),
          Rise(
            order: 4,
            child: Card2(
              onTap: () {
                Clipboard.setData(ClipboardData(text: me.ref));
                HapticFeedback.lightImpact();
                ScaffoldMessenger.of(context).showSnackBar(
                  SnackBar(
                    content: Text(tr('Ссылка скопирована', 'Link copied')),
                  ),
                );
              },
              child: Row(
                children: [
                  Expanded(
                    child: Text(
                      me.ref,
                      style: text.bodyLarge,
                      overflow: TextOverflow.ellipsis,
                    ),
                  ),
                  Icon(Icons.copy_rounded, color: p.muted),
                ],
              ),
            ),
          ),
          const SizedBox(height: 12),
          Pill(
            tr('Отправить другу', 'Send to a friend'),
            icon: Icons.ios_share_rounded,
            onTap: () => _open(
              'https://t.me/share/url?url=${Uri.encodeComponent(me.ref)}'
              '&text=${Uri.encodeComponent(tr('Freeward VPN: интернет, который не следит за тобой', 'Freeward VPN: the internet that does not watch you'))}',
            ),
          ),
        ],
      ),
    );
  }
}

class SettingsTab extends StatefulWidget {
  const SettingsTab({
    super.key,
    required this.api,
    required this.me,
    required this.onSignedOut,
    required this.onPay,
  });
  final Api api;
  final Me? me;
  final VoidCallback onSignedOut;
  final VoidCallback onPay;

  @override
  State<SettingsTab> createState() => _SettingsTabState();
}

/// Settings, ordered by what matters most: the account and its time at
/// the top in big type, then help and friends, then moving the account and
/// the look, and the small print at the very bottom in small type.
class _SettingsTabState extends State<SettingsTab> {
  String _version = '';

  @override
  void initState() {
    super.initState();
    PackageInfo.fromPlatform().then(
      (i) => mounted
          ? setState(() => _version = '${i.version} (${i.buildNumber})')
          : null,
    );
  }

  void _openFriends(Me me) {
    Buzz.pick();
    Navigator.of(context).push(
      MaterialPageRoute(
        builder: (context) => Scaffold(
          backgroundColor: Palette.of(context).bg,
          appBar: AppBar(
            backgroundColor: Colors.transparent,
            elevation: 0,
            foregroundColor: Palette.of(context).fg,
          ),
          body: FriendsTab(me: me),
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final p = Palette.of(context);
    final me = widget.me;
    final text = Theme.of(context).textTheme;
    final phoneAccount = widget.api.phoneAccount;

    return SafeArea(
      bottom: false,
      child: ListView(
        padding: const EdgeInsets.fromLTRB(20, 16, 20, 130),
        children: [
          Rise(child: _heading(context, tr('Настройки', 'Settings'))),

          // 1. The account and its time: the biggest thing on the page.
          if (me != null)
            Rise(
              child: Container(
                padding: const EdgeInsets.fromLTRB(22, 22, 22, 18),
                decoration: BoxDecoration(
                  color: p.surface,
                  borderRadius: BorderRadius.circular(30),
                ),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Row(
                      children: [
                        Container(
                          width: 54,
                          height: 54,
                          decoration: BoxDecoration(
                            color: p.fg,
                            borderRadius: BorderRadius.circular(18),
                          ),
                          child: Icon(
                            Icons.smartphone_rounded,
                            color: p.onFg,
                            size: 28,
                          ),
                        ),
                        const SizedBox(width: 14),
                        Expanded(
                          child: Column(
                            crossAxisAlignment: CrossAxisAlignment.start,
                            children: [
                              Text(
                                me.name.isEmpty
                                    ? tr('Этот телефон', 'This phone')
                                    : me.name,
                                style: text.titleLarge,
                                overflow: TextOverflow.ellipsis,
                              ),
                              Text(
                                phoneAccount
                                    ? tr(
                                        'Аккаунт этого телефона',
                                        'This phone\'s account',
                                      )
                                    : tr(
                                        'Вход через Telegram',
                                        'Signed in with Telegram',
                                      ),
                                style: text.bodyMedium,
                              ),
                            ],
                          ),
                        ),
                      ],
                    ),
                    const SizedBox(height: 18),
                    Text(
                      me.active
                          ? (me.lifetime
                                ? tr(
                                    'Подписка навсегда',
                                    'Subscription forever',
                                  )
                                : tr(
                                    'Подписка до ${me.until}',
                                    'Subscription until ${me.until}',
                                  ))
                          : tr('Подписки нет', 'No subscription'),
                      style: text.titleMedium,
                    ),
                    if (me.active && !me.lifetime)
                      Text(
                        tr('Осталось ${me.left}', '${me.left} left'),
                        style: text.bodyLarge?.copyWith(
                          color: me.soon ? p.bad : p.muted,
                        ),
                      ),
                    const SizedBox(height: 16),
                    if (!me.lifetime)
                      Pill(
                        me.active
                            ? tr('Продлить', 'Renew')
                            : tr('Купить', 'Buy'),
                        icon: Icons.credit_card_rounded,
                        onTap: widget.onPay,
                      ),
                  ],
                ),
              ),
            ),
          const SizedBox(height: 14),

          // 2. Help and friends: big, friendly, side by side.
          if (me != null)
            Rise(
              order: 1,
              child: Row(
                children: [
                  Expanded(
                    child: _BigTile(
                      icon: Icons.support_agent_rounded,
                      title: tr('Помощь', 'Help'),
                      sub: tr('Ответим в чате', 'We reply in chat'),
                      onTap: () => _open('https://t.me/${me.support}'),
                    ),
                  ),
                  const SizedBox(width: 12),
                  Expanded(
                    child: _BigTile(
                      icon: Icons.favorite_rounded,
                      title: tr('Друзья', 'Friends'),
                      sub: tr(
                        '${me.refPercent}% с оплат',
                        '${me.refPercent}% of payments',
                      ),
                      onTap: () => _openFriends(me),
                    ),
                  ),
                ],
              ),
            ),
          const SizedBox(height: 14),

          // The honest check of the connection, measured on this phone.
          Rise(
            order: 2,
            child: _SpeedCard(
              local:
                  defaultTargetPlatform == TargetPlatform.windows ||
                  (defaultTargetPlatform == TargetPlatform.iOS &&
                      widget.api.iosMode == 'proxy'),
            ),
          ),
          const SizedBox(height: 14),

          // 3. Moving to another phone.
          if (phoneAccount)
            Rise(
              order: 2,
              child: Group(
                children: [
                  Tile(
                    icon: Icons.upload_rounded,
                    title: tr(
                      'Перенести на новый телефон',
                      'Move to a new phone',
                    ),
                    onTap: () =>
                        showMoveOut(context, widget.api, widget.onSignedOut),
                  ),
                  Tile(
                    icon: Icons.download_rounded,
                    title: tr(
                      'Перенести с другого телефона',
                      'Move from another phone',
                    ),
                    onTap: () =>
                        showMoveIn(context, widget.api, widget.onSignedOut),
                  ),
                ],
              ),
            ),
          if (phoneAccount) const SizedBox(height: 14),

          // 4. The look.
          Rise(
            order: 3,
            child: Group(
              children: [
                Tile(
                  icon: Icons.brightness_6_rounded,
                  title: tr('Тема', 'Theme'),
                  trailing: _ThemeSwitch(
                    value: widget.api.theme,
                    onChanged: (v) {
                      Buzz.pick();
                      widget.api.theme = v;
                      themeChoice.value = v;
                      setState(() {});
                    },
                  ),
                ),
                if (defaultTargetPlatform == TargetPlatform.iOS)
                  Tile(
                    icon: Icons.smart_button_rounded,
                    title: 'Dynamic Island',
                    sub: switch (widget.api.island) {
                      'connected' => tr(
                        'Только когда подключено',
                        'Only while connected',
                      ),
                      'off' => tr('Выключен', 'Off'),
                      _ => tr(
                        'Всегда: можно подключиться оттуда',
                        'Always: connect from there too',
                      ),
                    },
                    onTap: () {
                      Buzz.pick();
                      widget.api.island = switch (widget.api.island) {
                        'always' => 'connected',
                        'connected' => 'off',
                        _ => 'always',
                      };
                      if (widget.api.island == 'off') Notice.end();
                      setState(() {});
                    },
                  ),
                if (defaultTargetPlatform == TargetPlatform.iOS)
                  Tile(
                    icon: Icons.swap_horiz_rounded,
                    title: tr('Способ на iPhone', 'iPhone mode'),
                    sub: widget.api.iosMode == 'proxy'
                        ? tr('Прокси (Wi-Fi)', 'Proxy (Wi-Fi)')
                        : tr('VPN', 'VPN'),
                    onTap: () {
                      Buzz.pick();
                      widget.api.iosMode = widget.api.iosMode == 'proxy'
                          ? 'vpn'
                          : 'proxy';
                      setState(() {});
                    },
                  ),
              ],
            ),
          ),
          const SizedBox(height: 22),

          // 5. The small print.
          Rise(
            order: 4,
            child: Wrap(
              alignment: WrapAlignment.center,
              spacing: 18,
              runSpacing: 4,
              children: [
                if (me != null && me.terms.isNotEmpty)
                  _SmallLink(tr('Условия', 'Terms'), () => _open(me.terms)),
                if (phoneAccount)
                  _SmallLink(
                    tr('Войти через Telegram', 'Sign in with Telegram'),
                    () {
                      Navigator.of(context).push(
                        MaterialPageRoute(
                          builder: (_) => LoginScreen(
                            api: widget.api,
                            onDone: () {
                              Navigator.of(context).pop();
                              widget.onSignedOut();
                            },
                          ),
                        ),
                      );
                    },
                  )
                else
                  _SmallLink(
                    tr('Выйти из Telegram', 'Sign out of Telegram'),
                    () async {
                      await widget.api.logout();
                      widget.onSignedOut();
                    },
                  ),
              ],
            ),
          ),
          const SizedBox(height: 10),
          Center(
            child: Text(
              'Freeward VPN $_version',
              style: text.bodyMedium?.copyWith(fontSize: 13),
            ),
          ),
        ],
      ),
    );
  }
}

/// A big square-ish tile for the things people look for most.
/// «Проверить связь»: ping, steadiness and download speed through the VPN,
/// measured right here, so the numbers are real.
class _SpeedCard extends StatefulWidget {
  const _SpeedCard({required this.local});
  final bool local;

  @override
  State<_SpeedCard> createState() => _SpeedCardState();
}

class _SpeedCardState extends State<_SpeedCard> {
  SpeedResult? _result;
  String? _step;

  Future<void> _run() async {
    if (_step != null) return;
    Buzz.push();
    setState(() => _step = 'ping');
    final result = await SpeedTest.run((s) {
      if (mounted) setState(() => _step = s);
    }, local: widget.local);
    if (!mounted) return;
    Buzz.success();
    setState(() {
      _result = result;
      _step = null;
    });
  }

  @override
  Widget build(BuildContext context) {
    final p = Palette.of(context);
    final text = Theme.of(context).textTheme;
    final r = _result;
    Widget figure(String value, String label) => Expanded(
      child: Column(
        children: [
          FittedBox(child: Text(value, style: text.titleLarge)),
          Text(
            label,
            style: text.bodyMedium?.copyWith(fontSize: 13),
            textAlign: TextAlign.center,
          ),
        ],
      ),
    );
    return Container(
      padding: const EdgeInsets.all(18),
      decoration: BoxDecoration(
        color: p.surface,
        borderRadius: BorderRadius.circular(26),
      ),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text(
            tr('Проверка связи', 'Connection check'),
            style: text.titleMedium,
          ),
          Text(
            tr(
              'Замер через VPN прямо на этом телефоне',
              'Measured through the VPN on this phone',
            ),
            style: text.bodyMedium,
          ),
          if (r != null) ...[
            const SizedBox(height: 14),
            Row(
              children: [
                figure(
                  r.pingMs == null ? '—' : '${r.pingMs} мс',
                  tr('пинг', 'ping'),
                ),
                figure(
                  r.mbps == null
                      ? '—'
                      : r.mbps!.toStringAsFixed(r.mbps! < 10 ? 1 : 0),
                  tr('Мбит/с', 'Mbit/s'),
                ),
                figure(
                  '${r.answered}/${r.tries}',
                  tr('стабильность', 'steadiness'),
                ),
              ],
            ),
          ],
          const SizedBox(height: 14),
          Pill(
            _step == null
                ? tr('Проверить связь', 'Check the connection')
                : (_step == 'ping'
                      ? tr('Меряем пинг…', 'Measuring ping…')
                      : tr('Меряем скорость…', 'Measuring speed…')),
            icon: Icons.speed_rounded,
            primary: false,
            busy: _step != null,
            onTap: _run,
          ),
        ],
      ),
    );
  }
}

class _BigTile extends StatelessWidget {
  const _BigTile({
    required this.icon,
    required this.title,
    required this.sub,
    required this.onTap,
  });
  final IconData icon;
  final String title, sub;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) {
    final p = Palette.of(context);
    final text = Theme.of(context).textTheme;
    return Pressable(
      onTap: onTap,
      child: Container(
        padding: const EdgeInsets.all(18),
        decoration: BoxDecoration(
          color: p.surface,
          borderRadius: BorderRadius.circular(26),
        ),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Container(
              width: 46,
              height: 46,
              decoration: BoxDecoration(
                color: p.soft,
                borderRadius: BorderRadius.circular(15),
              ),
              child: Icon(icon, color: p.fg, size: 25),
            ),
            const SizedBox(height: 14),
            Text(title, style: text.titleMedium),
            Text(
              sub,
              style: text.bodyMedium,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
            ),
          ],
        ),
      ),
    );
  }
}

/// Three round choices for the theme: auto, light, dark.
class _ThemeSwitch extends StatelessWidget {
  const _ThemeSwitch({required this.value, required this.onChanged});
  final String value;
  final ValueChanged<String> onChanged;

  @override
  Widget build(BuildContext context) {
    final p = Palette.of(context);
    Widget option(String v, IconData icon) {
      final on = value == v;
      return GestureDetector(
        onTap: () => onChanged(v),
        child: AnimatedContainer(
          duration: const Duration(milliseconds: 250),
          curve: Curves.easeOutCubic,
          width: 40,
          height: 34,
          margin: const EdgeInsets.only(left: 4),
          decoration: BoxDecoration(
            color: on ? p.fg : p.soft,
            borderRadius: BorderRadius.circular(17),
          ),
          child: Icon(icon, size: 18, color: on ? p.onFg : p.muted),
        ),
      );
    }

    return Row(
      mainAxisSize: MainAxisSize.min,
      children: [
        option('auto', Icons.brightness_auto_rounded),
        option('light', Icons.light_mode_rounded),
        option('dark', Icons.dark_mode_rounded),
      ],
    );
  }
}

class _SmallLink extends StatelessWidget {
  const _SmallLink(this.text, this.onTap);
  final String text;
  final VoidCallback onTap;

  @override
  Widget build(BuildContext context) => TextButton(
    onPressed: onTap,
    child: Text(
      text,
      style: TextStyle(
        color: Palette.of(context).muted,
        fontSize: 14,
        fontWeight: FontWeight.w600,
      ),
    ),
  );
}

/// The theme the person picked, read by the app root.
final themeChoice = ValueNotifier<String>('light');
