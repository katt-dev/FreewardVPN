import 'dart:async';
import 'dart:io';
import 'dart:math' as math;
import 'dart:ui' show AppExitResponse;

import 'package:flutter/material.dart';
import 'package:url_launcher/url_launcher.dart';

import 'api.dart';
import 'haptics.dart';
import 'logo.dart';
import 'look.dart';
import 'more.dart';
import 'notice.dart';
import 'substance.dart';
import 'tabbar.dart';
import 'vpn.dart';
import 'ward.dart';

/// The whole app: it loads (signs the phone in, reads the subscription,
/// finds servers) while the substance swirls in the middle, then the same
/// drop glides up and becomes the connect button, and four tabs appear.
class Shell extends StatefulWidget {
  const Shell({super.key, required this.api, required this.tunnel});
  final Api api;
  final Tunnel tunnel;

  @override
  State<Shell> createState() => _ShellState();
}

class _ShellState extends State<Shell> {
  int _tab = 1; // 0 pay, 1 home (in the middle), 2 settings
  Me? _me;
  String? _stage = ''; // what loading is doing now; null once ready
  bool _offline = false;
  int _boots = 0;
  AppLifecycleListener? _exit;

  @override
  void initState() {
    super.initState();
    // On a computer, closing the window switches the VPN off first, so the
    // Windows proxy setting never points at a core that is gone.
    if (Platform.isWindows) {
      _exit = AppLifecycleListener(
        onExitRequested: () async {
          await widget.tunnel.stop();
          return AppExitResponse.exit;
        },
      );
    }
    _boot();
  }

  void _say(String stage) {
    if (mounted) setState(() => _stage = stage);
  }

  /// Loads everything the home screen needs. It never gives up: without
  /// internet it says so and tries again every few seconds.
  Future<void> _boot() async {
    final run = ++_boots;
    final started = DateTime.now();
    setState(() {
      _stage = tr('Просыпаемся', 'Waking up');
      _offline = false;
      _tab = 1;
    });
    while (mounted && run == _boots) {
      try {
        if (!widget.api.signedIn) {
          _say(tr('Создаём ваш аккаунт', 'Making your account'));
          await widget.api.phoneSignIn();
        }
        _say(tr('Загружаем подписку', 'Loading your subscription'));
        Me me;
        try {
          me = await widget.api.me();
        } on SignedOut {
          _say(tr('Создаём ваш аккаунт', 'Making your account'));
          await widget.api.phoneSignIn();
          me = await widget.api.me();
        }
        _me = me;
        if (me.link.isNotEmpty) {
          _say(tr('Ищем быстрые серверы', 'Finding fast servers'));
          try {
            await widget.api.servers(me.link);
          } catch (_) {}
        }
        // Long enough to see the swirl, short enough not to wait for it.
        final shown = DateTime.now().difference(started);
        if (shown < const Duration(milliseconds: 1600))
          await Future.delayed(const Duration(milliseconds: 1600) - shown);
        _say(tr('Готово', 'Ready'));
        await Future.delayed(const Duration(milliseconds: 350));
        if (!mounted || run != _boots) return;
        setState(() {
          _stage = null;
          _offline = false;
        });
        Buzz.landed();
        return;
      } catch (_) {
        if (!mounted || run != _boots) return;
        setState(() {
          _offline = true;
          _stage = tr(
            'Нет связи с интернетом. Пробуем ещё раз...',
            'No internet. Trying again...',
          );
        });
        await Future.delayed(const Duration(seconds: 3));
      }
    }
  }

  Future<void> refresh() async {
    try {
      final me = await widget.api.me();
      if (mounted) setState(() => _me = me);
    } on SignedOut {
      _boot();
    } catch (_) {}
  }

  @override
  void dispose() {
    _exit?.dispose();
    super.dispose();
  }

  /// After switching accounts: everything loads again from the start.
  void _restart() {
    widget.tunnel.stop();
    _me = null;
    _boot();
  }

  @override
  Widget build(BuildContext context) {
    final p = Palette.of(context);
    final ready = _stage == null;
    final pages = [
      PlansTab(api: widget.api, me: _me, refresh: refresh),
      HomeTab(
        api: widget.api,
        tunnel: widget.tunnel,
        me: _me,
        stage: _stage,
        offline: _offline,
        refresh: refresh,
        openPlans: () => setState(() => _tab = 0),
      ),
      SettingsTab(
        api: widget.api,
        me: _me,
        onSignedOut: _restart,
        onPay: () => setState(() => _tab = 0),
      ),
    ];
    return Scaffold(
      extendBody: true,
      body: Stack(
        fit: StackFit.expand,
        children: [
          Lava(color: p.blob),
          AnimatedSwitcher(
            duration: const Duration(milliseconds: 320),
            switchInCurve: Curves.easeOutCubic,
            transitionBuilder: (child, a) => FadeTransition(
              opacity: a,
              child: ScaleTransition(
                scale: Tween(begin: 0.97, end: 1.0).animate(a),
                child: child,
              ),
            ),
            // On tablets and computers the pages keep a comfortable width
            // in the middle instead of stretching across the screen.
            child: Center(
              key: ValueKey(_tab),
              child: ConstrainedBox(
                constraints: const BoxConstraints(maxWidth: 560),
                child: pages[_tab],
              ),
            ),
          ),
        ],
      ),
      bottomNavigationBar: AnimatedSlide(
        offset: ready ? Offset.zero : const Offset(0, 1.6),
        duration: const Duration(milliseconds: 700),
        curve: Curves.easeOutBack,
        child: SafeArea(
          minimum: const EdgeInsets.fromLTRB(16, 0, 16, 12),
          child: Align(
            heightFactor: 1,
            child: ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 520),
              child: LiquidTabBar(
                index: _tab,
                onTap: (i) {
                  if (ready && i != _tab) setState(() => _tab = i);
                },
                items: [
                  (Icons.credit_card_rounded, tr('Оплата', 'Pay')),
                  (Icons.power_settings_new_rounded, tr('Главная', 'Home')),
                  (Icons.settings_rounded, tr('Настройки', 'Settings')),
                ],
              ),
            ),
          ),
        ),
      ),
    );
  }
}

/// How fast the traffic is, from 0 (quiet) to 1 (around 10 MB/s and up),
/// on a log scale so a page load and a video both show.
double _loadOf(double bytes) {
  if (bytes <= 0) return 0;
  return (math.log(1 + bytes / 1024) / math.ln10 / 4).clamp(0.0, 1.0);
}

/// Speed readings jump from second to second. This keeps a calm average
/// over the last several seconds, which is what a person wants to read.
class _Calm {
  double value = 0;
  void add(int sample, {bool reset = false}) {
    value = reset ? sample.toDouble() : value + (sample - value) * 0.18;
  }
}

class HomeTab extends StatefulWidget {
  const HomeTab({
    super.key,
    required this.api,
    required this.tunnel,
    required this.me,
    required this.stage,
    required this.offline,
    required this.refresh,
    required this.openPlans,
  });
  final Api api;
  final Tunnel tunnel;
  final Me? me;
  final String? stage; // null once loading is done
  final bool offline;
  final Future<void> Function() refresh;
  final VoidCallback openPlans;

  @override
  State<HomeTab> createState() => _HomeTabState();
}

class _HomeTabState extends State<HomeTab> {
  static TunnelStatus _status = const TunnelStatus(
    Link.off,
  ); // survives tab switches
  static final _down = _Calm(), _up = _Calm();
  // The person wants the VPN on: a drop they did not ask for is repaired.
  static bool _wanted = false;
  static Timer? _retry;
  static int _tries = 0;
  StreamSubscription<TunnelStatus>? _sub;
  List<Server> _servers = [];
  final Map<String, int?> _pings = {};
  Timer? _clock;
  bool _trialBusy = false;

  @override
  void initState() {
    super.initState();
    _sub = widget.tunnel.status.listen((s) {
      if (!mounted) return;
      final was = _status.link;
      if (s.link == Link.on && was != Link.on) Buzz.connected();
      if (s.link == Link.off && was == Link.on) Buzz.disconnected();
      if (s.link == Link.failed && was != Link.failed) Buzz.failed();
      final fresh = s.link == Link.on && _status.link != Link.on;
      if (s.link != Link.connecting) _step = null;
      _down.add(s.down, reset: fresh);
      _up.add(s.up, reset: fresh);
      setState(() => _status = s);
      if (s.link == Link.failed && Platform.isIOS) _explainIos(s.note);
      if (s.link == Link.on) _tellOutside();
      if (s.link != Link.on && was == Link.on) _offOutside();
      if (s.link == Link.on && was != Link.on) _measure();
      if (s.link == Link.on) {
        _tries = 0;
        _retry?.cancel();
      }
      if ((s.link == Link.off || s.link == Link.failed) && was != s.link)
        _repair(s.note);
      if (s.link == Link.connecting &&
          was != Link.connecting &&
          widget.api.island != 'off') {
        final server = _server;
        Notice.showConnecting(
          server == null ? '' : _ServerChips._split(server.name).$2,
        );
      }
    });
    _clock = Timer.periodic(const Duration(seconds: 1), (_) {
      if (mounted && (_status.link == Link.on || _urgent(widget.me))) {
        setState(() {});
      }
      if (_status.link == Link.on) _tellOutside();
      // The quality: how fast the server answers, every ten seconds.
      if (_status.link == Link.on && DateTime.now().second % 10 == 0)
        _measure();
    });
    Notice.onAction(
      next: _nextServer,
      connect: () async {
        if (_status.link == Link.off || _status.link == Link.failed)
          await _toggle();
      },
      userStop: _giveUp,
    );
    if (widget.stage == null) _offOutside();
    _servers = _parse(widget.api.savedServers);
    _pingAll();
  }

  @override
  void didUpdateWidget(HomeTab old) {
    super.didUpdateWidget(old);
    if (old.stage != null && widget.stage == null) {
      _offOutside();
      _servers = _parse(widget.api.savedServers);
      _pingAll();
    }
    if (old.me?.link != widget.me?.link && widget.stage == null) _loadServers();
  }

  List<Server> _parse(List<String> lines) {
    final out = <Server>[];
    for (final l in lines) {
      try {
        out.add(Server(l));
      } catch (_) {}
    }
    return out;
  }

  void _pingAll() {
    for (final s in _servers) {
      s.ping().then((ms) {
        if (mounted) setState(() => _pings[s.share] = ms);
      });
    }
  }

  Future<void> _loadServers() async {
    final link = widget.me?.link ?? '';
    if (link.isEmpty) return;
    try {
      final got = _parse(await widget.api.servers(link));
      if (mounted && got.isNotEmpty) setState(() => _servers = got);
    } catch (_) {}
    _pingAll();
  }

  /// The chosen server, or on "auto" the one that answers fastest.
  Server? get _server {
    final chosen = widget.api.chosenServer;
    for (final s in _servers) {
      if (s.share == chosen) return s;
    }
    final alive = _servers.where((s) => _pings[s.share] != null).toList()
      ..sort((a, b) => _pings[a.share]!.compareTo(_pings[b.share]!));
    return alive.isNotEmpty
        ? alive.first
        : (_servers.isNotEmpty ? _servers.first : null);
  }

  /// The ping to the server, measured every ten seconds while connected.
  int? _quality; // milliseconds to the server, null while unknown

  Future<void> _measure() async {
    final server = _server;
    if (server == null) return;
    final ms = await server.ping();
    if (mounted) setState(() => _quality = ms);
    _tellOutside();
  }

  /// The ping in words, and a level for the Android notification.
  (int, String) get _qualityWords {
    final ms = _quality;
    if (ms == null) return (0, tr('Пинг…', 'Ping…'));
    final words = tr('Пинг $ms мс', 'Ping $ms ms');
    return (ms < 90 ? 3 : (ms < 200 ? 2 : 1), words);
  }

  /// The notification (Android) or Live Activity (iPhone) while connected.
  void _tellOutside() {
    final server = _server;
    if (server == null || widget.api.island == 'off') return;
    final (level, words) = _qualityWords;
    Notice.show(
      server: _ServerChips._split(server.name).$2,
      quality: words,
      level: level,
      speed: _status.measured
          ? '↓ ${_speed(_down.value)}  ↑ ${_speed(_up.value)}'
          : '',
    );
  }

  /// Switched off: the iPhone keeps a «Connect» Live Activity if the person
  /// wants it always, otherwise it goes.
  void _offOutside() {
    _quality = null;
    if (widget.api.island == 'always' && widget.me?.active == true) {
      Notice.showOff();
    } else {
      Notice.end();
    }
  }

  /// Connects through Ward. On «Auto» every server is a way and Ward keeps
  /// the fastest one that works, moving on by itself if one gets blocked;
  /// a server the person picked is used alone, as they asked.
  Future<void> _start(Server server, {IosMode? mode}) {
    final auto = widget.api.chosenServer == null;
    final config = Ward.config(auto ? _servers : [server], first: server);
    final how =
        mode ?? (widget.api.iosMode == 'proxy' ? IosMode.proxy : IosMode.vpn);
    return widget.tunnel.start(server, mode: how, config: config);
  }

  /// «Next server» from outside the app: the next one in the list.
  Future<void> _nextServer() async {
    if (_servers.isEmpty) return;
    final now = _server;
    final at = now == null
        ? -1
        : _servers.indexWhere((s) => s.share == now.share);
    final next = _servers[(at + 1) % _servers.length];
    widget.api.chosenServer = next.share;
    Buzz.pick();
    if (mounted) setState(() {});
    if (_status.link == Link.on) await _start(next);
  }

  /// The person switched it off on purpose: no reconnecting.
  void _giveUp() {
    _wanted = false;
    _retry?.cancel();
    _tries = 0;
  }

  /// The connection dropped without the person asking (the network changed,
  /// the phone slept, the core stopped): connect again after 2, 5, 10, then
  /// every 30 seconds, until it works or they switch it off.
  Future<void> _repair(String? why) async {
    if (!_wanted) return;
    if (await widget.api.takeUserStopped()) {
      _giveUp(); // «Disconnect» in the Android notification
      return;
    }
    // These need the person, not another try.
    if (why == 'no_vpn_right' || why == 'permission') {
      _giveUp();
      return;
    }
    const waits = [2, 5, 10, 30];
    final wait = waits[_tries.clamp(0, waits.length - 1)];
    _tries++;
    _retry?.cancel();
    _retry = Timer(Duration(seconds: wait), () async {
      if (!_wanted || !mounted) return;
      if (_status.link == Link.on || _status.link == Link.connecting) return;
      if (_server == null) await _loadServers();
      final server = _server;
      if (server != null) await _start(server);
    });
  }

  /// What connecting is doing right now, shown under «Подключение».
  String? _step;

  void _stepTo(String? step) {
    if (mounted) setState(() => _step = step);
  }

  /// Less than three days left: the home screen shows a ticking clock.
  bool _urgent(Me? me) {
    if (me == null || !me.active || me.lifetime || me.expiresMs == 0)
      return false;
    final left = DateTime.fromMillisecondsSinceEpoch(me.expiresMs)
        .difference(DateTime.now());
    return left < const Duration(days: 3);
  }

  String _leftText(Me me) {
    if (me.lifetime) return tr('Навсегда', 'Forever');
    if (!_urgent(me)) return me.left;
    var left = DateTime.fromMillisecondsSinceEpoch(me.expiresMs)
        .difference(DateTime.now());
    if (left.isNegative) left = Duration.zero;
    String two(int n) => n.toString().padLeft(2, '0');
    final clock =
        '${two(left.inHours % 24)}:${two(left.inMinutes % 60)}:${two(left.inSeconds % 60)}';
    return left.inDays > 0 ? '${left.inDays} ${tr('д', 'd')} $clock' : clock;
  }

  Future<void> _toggle() async {
    if (widget.stage != null) return;
    Buzz.push();
    final me = widget.me;
    if (_status.link == Link.on ||
        _status.link == Link.connecting ||
        _step != null) {
      _stepTo(null);
      _giveUp();
      await widget.tunnel.stop();
      return;
    }
    if (me == null) return;
    if (!me.active) {
      me.trial ? _takeTrial() : widget.openPlans();
      return;
    }
    _stepTo(
      widget.api.chosenServer == null
          ? tr('Выбираем самый быстрый сервер', 'Picking the fastest server')
          : tr('Проверяем сервер', 'Checking the server'),
    );
    if (_server == null || _pings.isEmpty) {
      await _loadServers();
      if (_server == null) {
        _stepTo(null);
        Buzz.deny();
        return;
      }
    }
    if (_step == null) return; // cancelled meanwhile
    _wanted = true;
    _tries = 0;
    final server = _server!;
    _stepTo(tr('Включаем защиту', 'Turning protection on'));
    final mode = widget.api.iosMode == 'proxy' ? IosMode.proxy : IosMode.vpn;
    await _start(server, mode: mode);
    if (_step != null && _status.link != Link.on) {
      _stepTo(tr('Соединяемся: ${server.name}', 'Connecting: ${server.name}'));
    }
  }

  Future<void> _takeTrial() async {
    setState(() => _trialBusy = true);
    try {
      await widget.api.trial();
      await widget.refresh();
      await _loadServers();
      Buzz.success();
    } catch (_) {
      Buzz.deny();
    } finally {
      if (mounted) setState(() => _trialBusy = false);
    }
  }

  /// iOS refused the real VPN (a free Apple ID signature has no right to
  /// it). The app switches to the proxy at once and shows the one-time step.
  Future<void> _explainIos(String? why) async {
    final server = _server;
    if (why == 'no_vpn_right' &&
        widget.api.iosMode == 'vpn' &&
        server != null) {
      widget.api.iosMode = 'proxy';
      await _start(server, mode: IosMode.proxy);
    }
    if (!mounted) return;
    showModalBottomSheet(
      context: context,
      backgroundColor: Palette.of(context).bg,
      showDragHandle: true,
      isScrollControlled: true,
      builder: (_) => IosHelp(link: widget.me?.raw['connect'] as String? ?? ''),
    );
  }

  String _clockText() {
    final since = _status.since;
    if (since == null) return '';
    final d = DateTime.now().difference(since);
    String two(int n) => n.toString().padLeft(2, '0');
    return '${two(d.inHours)}:${two(d.inMinutes % 60)}:${two(d.inSeconds % 60)}';
  }

  /// Rounded so the figure does not flicker: 0.0 KB/s, 140 KB/s, 2.4 MB/s.
  String _speed(double bytes) {
    final kb = bytes / 1024;
    if (kb < 10) return '${kb.toStringAsFixed(1)} ${tr('КБ/с', 'KB/s')}';
    if (kb < 1024) return '${(kb / 10).round() * 10} ${tr('КБ/с', 'KB/s')}';
    return '${(kb / 1024).toStringAsFixed(1)} ${tr('МБ/с', 'MB/s')}';
  }

  @override
  void dispose() {
    _sub?.cancel();
    _clock?.cancel();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final p = Palette.of(context);
    final me = widget.me;
    final text = Theme.of(context).textTheme;
    final booting = widget.stage != null;
    // Connecting starts the moment the button is pressed, before the
    // tunnel itself reports anything.
    final link = _step != null && _status.link != Link.on
        ? Link.connecting
        : _status.link;
    final paid = me != null && me.active;
    final mood = booting
        ? Mood.boot
        : switch (link) {
            Link.on => Mood.on,
            Link.connecting => Mood.connecting,
            Link.failed => Mood.failed,
            Link.off => Mood.off,
          };
    final title = switch (link) {
      Link.on => tr('Защищено', 'Protected'),
      Link.connecting => tr('Подключение', 'Connecting'),
      Link.failed => tr('Не получилось', 'Did not work'),
      Link.off =>
        me != null && !me.active
            ? (me.trial
                  ? tr('Добро пожаловать', 'Welcome')
                  : tr('Подписка закончилась', 'Subscription ended'))
            : tr('Выключено', 'Off'),
    };
    final hint = switch (link) {
      Link.on => tr(
        'Нажмите на шар, чтобы отключить',
        'Tap the orb to disconnect',
      ),
      Link.connecting =>
        _step ?? tr('Соединяемся с сервером', 'Reaching the server'),
      Link.failed => tr('Нажмите на значок ещё раз', 'Tap the sign again'),
      Link.off =>
        me != null && !me.active
            ? (me.trial
                  ? tr(
                      'Купите сразу или попробуйте бесплатно',
                      'Buy now or try it free',
                    )
                  : tr('Оплатите, и всё заработает', 'Pay and it works again'))
            : tr(
                'Нажмите на значок, чтобы подключить',
                'Tap the sign to connect',
              ),
    };
    final (
      String label,
      IconData icon,
      bool primary,
      VoidCallback? action,
    ) = !paid && me != null
        ? (
            tr('Купить', 'Buy'),
            Icons.credit_card_rounded,
            true,
            widget.openPlans,
          )
        : switch (link) {
            Link.on => (
              tr('Отключить', 'Disconnect'),
              Icons.power_settings_new_rounded,
              false,
              _toggle,
            ),
            Link.connecting => (
              tr('Отменить', 'Cancel'),
              Icons.close_rounded,
              false,
              _toggle,
            ),
            _ => (
              tr('Подключить', 'Connect'),
              Icons.power_settings_new_rounded,
              true,
              _toggle,
            ),
          };

    return SafeArea(
      bottom: false,
      child: LayoutBuilder(
        builder: (context, box) {
          final w = box.maxWidth, h = box.maxHeight;
          // With a subscription the drop itself is the button, so it gets
          // the room a separate button would take.
          const top = 66.0, bar = 104.0;
          // With a subscription the substance itself is the button, so it
          // takes the room a separate button would.
          final below = paid ? 190.0 : 270.0;
          // The drop and the words under it share the space between the top
          // line and the bar, as one group in its middle: no empty bottom,
          // nothing pushed up.
          final room = h - top - bar;
          final homeSize = ((room - below - 24) / 0.88)
              .clamp(170.0, math.min(w * 0.86, 420.0))
              .toDouble();
          // The shapes fill about 70% of their box, so the words start a
          // little inside the box's bottom edge, right under the sign.
          final drawn = homeSize * 0.88;
          final groupTop = top + math.max(0.0, (room - drawn - below) / 2);
          final bootSize = math.min(w * 0.72, 330.0);
          final bootTop = (h - bootSize) / 2 - 10;
          final size = booting ? bootSize : homeSize;
          const glide = Duration(milliseconds: 950);
          const curve = Curves.easeInOutCubicEmphasized;

          // The page fills the screen itself: the tab switcher around it
          // would otherwise shrink it to the top line and cut the rest off.
          return SizedBox(
            width: w,
            height: h,
            child: Stack(
              clipBehavior: Clip.none,
              children: [
                // The top line: the mark, the name, how long is left.
                AnimatedOpacity(
                  opacity: booting ? 0 : 1,
                  duration: const Duration(milliseconds: 500),
                  child: Padding(
                    padding: const EdgeInsets.fromLTRB(20, 10, 20, 0),
                    child: SizedBox(
                      height: 48,
                      child: Row(
                        children: [
                          Logo(color: p.fg, height: 30),
                          const SizedBox(width: 12),
                          Text('Freeward', style: text.titleLarge),
                          const Spacer(),
                          if (paid) _Chip(_leftText(me), urgent: _urgent(me)),
                        ],
                      ),
                    ),
                  ),
                ),

                // Loading: the mark and the name above the swirl.
                Positioned(
                  left: 0,
                  right: 0,
                  top: math.max(8.0, bootTop - 128),
                  child: IgnorePointer(
                    child: AnimatedOpacity(
                      opacity: booting ? 1 : 0,
                      duration: const Duration(milliseconds: 450),
                      child: AnimatedSlide(
                        offset: booting ? Offset.zero : const Offset(0, -0.4),
                        duration: glide,
                        curve: curve,
                        child: Column(
                          children: [
                            Logo(color: p.fg, height: 58),
                            const SizedBox(height: 12),
                            Text('Freeward', style: text.displaySmall),
                          ],
                        ),
                      ),
                    ),
                  ),
                ),

                // Loading: what it is doing right now, under the swirl.
                Positioned(
                  left: 24,
                  right: 24,
                  top: bootTop + bootSize + 8,
                  child: IgnorePointer(
                    child: AnimatedOpacity(
                      opacity: booting ? 1 : 0,
                      duration: const Duration(milliseconds: 400),
                      child: Column(
                        children: [
                          Text(
                            tr('Загрузка', 'Loading'),
                            style: text.titleLarge,
                          ),
                          const SizedBox(height: 8),
                          AnimatedSwitcher(
                            duration: const Duration(milliseconds: 300),
                            transitionBuilder: (c, a) => FadeTransition(
                              opacity: a,
                              child: SlideTransition(
                                position: Tween(
                                  begin: const Offset(0, .4),
                                  end: Offset.zero,
                                ).animate(a),
                                child: c,
                              ),
                            ),
                            child: Text(
                              widget.stage ?? '',
                              key: ValueKey(widget.stage),
                              textAlign: TextAlign.center,
                              style: text.bodyLarge?.copyWith(
                                color: widget.offline ? p.bad : p.muted,
                              ),
                            ),
                          ),
                        ],
                      ),
                    ),
                  ),
                ),

                // The substance itself: centre stage while loading, then it glides
                // up and becomes the connect button.
                AnimatedPositioned(
                  duration: glide,
                  curve: curve,
                  left: (w - size) / 2,
                  top: booting ? bootTop : groupTop,
                  width: size,
                  height: size,
                  child: LayoutBuilder(
                    builder: (context, b) => Substance(
                      mood: mood,
                      ink: p.fg,
                      size: b.maxWidth,
                      load: _loadOf(_down.value + _up.value),
                      onTap: booting ? null : (paid ? _toggle : action),
                    ),
                  ),
                ),

                // Home: the state in big words, one big button, the server.
                Positioned(
                  left: 20,
                  right: 20,
                  top: groupTop + drawn,
                  child: IgnorePointer(
                    ignoring: booting,
                    child: AnimatedOpacity(
                      opacity: booting ? 0 : 1,
                      duration: const Duration(milliseconds: 700),
                      curve: const Interval(0.4, 1),
                      child: AnimatedSlide(
                        offset: booting ? const Offset(0, 0.12) : Offset.zero,
                        duration: glide,
                        curve: curve,
                        child: Column(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            AnimatedSwitcher(
                              duration: const Duration(milliseconds: 350),
                              transitionBuilder: (c, a) => FadeTransition(
                                opacity: a,
                                child: SlideTransition(
                                  position: Tween(
                                    begin: const Offset(0, .3),
                                    end: Offset.zero,
                                  ).animate(a),
                                  child: c,
                                ),
                              ),
                              child: Text(
                                title,
                                key: ValueKey(title),
                                textAlign: TextAlign.center,
                                style: text.displaySmall?.copyWith(
                                  color: link == Link.on ? p.good : p.fg,
                                ),
                              ),
                            ),
                            const SizedBox(height: 4),
                            Text(
                              hint,
                              textAlign: TextAlign.center,
                              style: text.bodyLarge?.copyWith(
                                color: p.muted,
                                fontFeatures: const [
                                  FontFeature.tabularFigures(),
                                ],
                              ),
                            ),
                            SizedBox(
                              height: 30,
                              child: link == Link.on
                                  ? Row(
                                      mainAxisAlignment:
                                          MainAxisAlignment.center,
                                      children: [
                                        Text(
                                          '${_clockText()}     ',
                                          style: text.bodyMedium,
                                        ),
                                        // Speeds only where the phone reports them.
                                        if (_status.measured) ...[
                                          Icon(
                                            Icons.south_rounded,
                                            size: 18,
                                            color: p.muted,
                                          ),
                                          Text(
                                            ' ${_speed(_down.value)}     ',
                                            style: text.bodyMedium,
                                          ),
                                          Icon(
                                            Icons.north_rounded,
                                            size: 18,
                                            color: p.muted,
                                          ),
                                          Text(
                                            ' ${_speed(_up.value)}',
                                            style: text.bodyMedium,
                                          ),
                                        ],
                                      ],
                                    )
                                  : null,
                            ),
                            const SizedBox(height: 10),
                            if (!paid && me != null) ...[
                              Pill(
                                label,
                                icon: icon,
                                primary: primary,
                                onTap: action,
                              ),
                              const SizedBox(height: 12),
                            ],
                            // A new phone chooses: buy now, or try it free first.
                            if (!paid && me != null && me.trial)
                              Pill(
                                tr(
                                  '${me.trialText} бесплатно',
                                  '${me.trialText} free',
                                ),
                                icon: Icons.card_giftcard_rounded,
                                primary: false,
                                busy: _trialBusy,
                                onTap: _takeTrial,
                              ),
                            if (paid)
                              _ServerChips(
                                servers: _servers,
                                chosen: widget.api.chosenServer,
                                onPick: (share) {
                                  widget.api.chosenServer = share;
                                  Buzz.pick();
                                  setState(() {});
                                  if (_status.link == Link.on &&
                                      _server != null) {
                                    _start(_server!);
                                  }
                                },
                              ),
                          ],
                        ),
                      ),
                    ),
                  ),
                ),
              ],
            ),
          );
        },
      ),
    );
  }
}

/// The server choice, right on the home screen: one big tap per country.
/// "Auto" lets the app pick.
class _ServerChips extends StatelessWidget {
  const _ServerChips({
    required this.servers,
    required this.chosen,
    required this.onPick,
  });
  final List<Server> servers;
  final String? chosen;
  final ValueChanged<String?> onPick;

  /// "🇳🇱 Нидерланды - Амстердам" becomes the flag and "Амстердам".
  static (String, String) _split(String name) {
    final flag = RegExp(
      r'^((?:[\u{1F1E6}-\u{1F1FF}]){2})\s*',
      unicode: true,
    ).firstMatch(name);
    var rest = flag == null ? name : name.substring(flag.end);
    final dash = rest.lastIndexOf(' - ');
    if (dash > 0) rest = rest.substring(dash + 3);
    return (flag?.group(1) ?? '🌐', rest.trim());
  }

  @override
  Widget build(BuildContext context) {
    if (servers.isEmpty) {
      return SizedBox(
        height: 60,
        child: Center(
          child: Text(
            tr('Загружаем серверы...', 'Loading servers...'),
            style: Theme.of(context).textTheme.bodyMedium,
          ),
        ),
      );
    }
    // The same liquid selector as the bottom bar: it flows to the server,
    // and can be held and dragged.
    final picked = chosen == null
        ? 0
        : 1 + servers.indexWhere((s) => s.share == chosen);
    return LiquidTabBar(
      index: picked < 0 ? 0 : picked,
      height: 60,
      segments: [
        ('⚡', tr('Авто', 'Auto')),
        for (final s in servers) _split(s.name),
      ],
      onTap: (i) => onPick(i == 0 ? null : servers[i - 1].share),
    );
  }
}

class _Chip extends StatelessWidget {
  const _Chip(this.text, {this.urgent = false});
  final String text;
  final bool urgent; // little time left: a clock and the warning colour

  @override
  Widget build(BuildContext context) {
    final p = Palette.of(context);
    final color = urgent ? p.bad : p.fg;
    return AnimatedContainer(
      duration: const Duration(milliseconds: 300),
      padding: const EdgeInsets.symmetric(horizontal: 14, vertical: 8),
      decoration: BoxDecoration(
        color: urgent ? p.bad.withValues(alpha: 0.12) : p.surface,
        borderRadius: BorderRadius.circular(22),
      ),
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          Icon(
            urgent ? Icons.schedule_rounded : Icons.event_available_rounded,
            size: 18,
            color: color,
          ),
          const SizedBox(width: 6),
          Text(
            text,
            style: TextStyle(
              color: color,
              fontWeight: FontWeight.w700,
              fontSize: 15,
              fontFeatures: const [FontFeature.tabularFigures()],
            ),
          ),
        ],
      ),
    );
  }
}

/// On an iPhone signed with a free Apple ID iOS refuses the VPN part. This
/// sheet says so plainly; the proxy is already on, and Happ is the backup.
class IosHelp extends StatelessWidget {
  const IosHelp({super.key, required this.link});
  final String link;

  @override
  Widget build(BuildContext context) {
    final text = Theme.of(context).textTheme;
    return SafeArea(
      child: SingleChildScrollView(
        padding: const EdgeInsets.fromLTRB(24, 0, 24, 16),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Text(
              tr('iPhone не дал включить VPN', 'The iPhone refused the VPN'),
              style: text.titleLarge,
            ),
            const SizedBox(height: 10),
            Text(
              tr(
                'Так бывает, когда приложение подписано бесплатным Apple ID: iOS разрешает VPN только приложениям с платной подписью. Поэтому мы включили режим «Прокси». Ему нужна одна настройка:',
                'This happens when the app is signed with a free Apple ID: iOS allows a VPN only for apps with a paid signature. So we turned on proxy mode. It needs one setting:',
              ),
              style: text.bodyLarge,
            ),
            const SizedBox(height: 16),
            const ProxySteps(embedded: true),
            const SizedBox(height: 16),
            Pill(
              tr('Или подключить через Happ', 'Or connect with Happ'),
              primary: false,
              onTap: () {
                // The bot's own connect page adds the subscription to Happ, or
                // sends the person to the store when Happ is missing.
                launchUrl(
                  Uri.parse(link),
                  mode: LaunchMode.externalApplication,
                );
              },
            ),
          ],
        ),
      ),
    );
  }
}

/// The one-time Wi-Fi setting the proxy mode needs.
class ProxySteps extends StatelessWidget {
  const ProxySteps({super.key, this.embedded = false});
  final bool embedded;

  @override
  Widget build(BuildContext context) {
    final text = Theme.of(context).textTheme;
    final steps = [
      tr(
        'Откройте Настройки → Wi-Fi и нажмите ⓘ рядом с вашей сетью.',
        'Open Settings → Wi-Fi and tap ⓘ next to your network.',
      ),
      tr(
        'Внизу: «Настройка прокси» → «Авто».',
        'At the bottom: «Configure Proxy» → «Automatic».',
      ),
      tr(
        'В поле URL впишите: http://127.0.0.1:10810/proxy.pac',
        'In the URL field type: http://127.0.0.1:10810/proxy.pac',
      ),
      tr(
        'Сохраните и вернитесь сюда, нажмите на значок.',
        'Save, come back and tap the sign.',
      ),
    ];
    final body = Column(
      mainAxisSize: MainAxisSize.min,
      crossAxisAlignment: CrossAxisAlignment.start,
      children: [
        if (!embedded) ...[
          Text(
            tr('Режим «Прокси»: один раз', 'Proxy mode: once'),
            style: text.titleLarge,
          ),
          const SizedBox(height: 12),
        ],
        for (var i = 0; i < steps.length; i++)
          Rise(
            order: i,
            child: Padding(
              padding: const EdgeInsets.only(bottom: 10),
              child: Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  CircleAvatar(
                    radius: 13,
                    child: Text(
                      '${i + 1}',
                      style: const TextStyle(fontSize: 13),
                    ),
                  ),
                  const SizedBox(width: 12),
                  Expanded(child: Text(steps[i], style: text.bodyLarge)),
                ],
              ),
            ),
          ),
        Text(
          tr(
            'Работает только на Wi-Fi. Если приложение закрыть, интернет пойдёт напрямую, без VPN.',
            'Works on Wi-Fi only. If the app is closed, the internet goes directly, without the VPN.',
          ),
          style: text.bodyMedium,
        ),
      ],
    );
    if (embedded) return body;
    return SafeArea(
      child: Padding(
        padding: const EdgeInsets.fromLTRB(24, 0, 24, 16),
        child: body,
      ),
    );
  }
}
