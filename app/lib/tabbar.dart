import 'dart:async';
import 'dart:math' as math;
import 'dart:ui' as ui;

import 'package:flutter/material.dart';
import 'package:flutter/scheduler.dart';

import 'haptics.dart';
import 'look.dart';

/// The bottom bar. Its selector is a drop of the same liquid as the
/// substance: it flows to the chosen tab on a spring, stretches while it
/// moves, never quite stands still, and can be held and dragged with a
/// finger, like on an iPhone.
class LiquidTabBar extends StatefulWidget {
  const LiquidTabBar({
    super.key,
    required this.index,
    this.items = const [],
    this.segments,
    this.height = 76,
    required this.onTap,
  });
  final int index;
  final List<(IconData, String)> items;

  /// A one-line choice instead of tabs: an emoji and a word per segment
  /// (the server choice on the home screen).
  final List<(String, String)>? segments;
  final double height;
  final ValueChanged<int> onTap;

  int get count => segments?.length ?? items.length;

  @override
  State<LiquidTabBar> createState() => _LiquidTabBarState();
}

class _LiquidTabBarState extends State<LiquidTabBar>
    with SingleTickerProviderStateMixin {
  static ui.FragmentProgram? _program;
  ui.FragmentShader? _shader;
  late final Ticker _ticker;
  Duration _last = Duration.zero;
  double _time = 0;
  final _random = math.Random();
  late final double _seed = _random.nextDouble() * 10;

  // The selector's centre, as a tab position (0 = first tab), on a spring.
  late double _x = widget.index.toDouble(), _v = 0;
  double? _finger; // while dragging: where the finger is, as a tab position
  int _under = -1; // the tab under the selector, for a click when it changes
  double _trail = 0; // the trailing drop lags behind the selector
  double _grow = 0; // 1 while held: the selector swells like on an iPhone
  Timer? _hold; // a finger resting on the bar this long picks it up

  @override
  void initState() {
    super.initState();
    _under = widget.index;
    _trail = _x;
    _ticker = createTicker(_tick)..start();
    () async {
      _program ??= await ui.FragmentProgram.fromAsset('shaders/blob.frag');
      if (mounted) setState(() => _shader = _program!.fragmentShader());
    }();
  }

  void _tick(Duration now) {
    final dt = math.min((now - _last).inMicroseconds / 1e6, 0.033);
    _last = now;
    _time += dt;
    final target = _finger ?? widget.index.toDouble();
    // A soft spring that overshoots only slightly, like a drop of mercury.
    const stiffness = 120.0, damping = 17.0;
    _v += (stiffness * (target - _x) - damping * _v) * dt;
    _x += _v * dt;
    _trail += (_x - _trail) * (1 - math.exp(-9 * dt));
    _grow += ((_finger != null ? 1.0 : 0.0) - _grow) * (1 - math.exp(-16 * dt));
    final under = _x.round().clamp(0, widget.count - 1);
    if (under != _under) {
      _under = under;
      if (_finger != null) Buzz.pick();
    }
    setState(() {});
    // At rest nothing moves, so nothing is drawn: the ticker sleeps.
    final settled =
        _finger == null &&
        (_x - target).abs() < 1e-3 &&
        _v.abs() < 1e-3 &&
        (_trail - _x).abs() < 1e-3 &&
        _grow < 1e-3;
    if (settled) {
      _x = target;
      _ticker.stop();
    }
  }

  void _wake() {
    if (_ticker.isActive) return;
    _last = Duration.zero;
    _ticker.start();
  }

  @override
  void didUpdateWidget(LiquidTabBar old) {
    super.didUpdateWidget(old);
    if (old.index != widget.index) _wake();
  }

  double _toTab(double dx, double width) =>
      (dx / (width / widget.count) - 0.5).clamp(0.0, widget.count - 1.0);

  /// Picks the selector up under the finger.
  void _pickUp(double at) {
    _wake();
    if (_finger == null) Buzz.press();
    setState(() => _finger = at);
  }

  /// Lets go: the tab where the selector stopped is chosen.
  void _letGo() {
    _hold?.cancel();
    final at = _finger;
    if (at == null) return;
    _wake();
    setState(() => _finger = null);
    Buzz.pick();
    widget.onTap(at.round());
  }

  @override
  void dispose() {
    _hold?.cancel();
    _ticker.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final p = Palette.of(context);
    return Container(
      height: widget.height,
      decoration: BoxDecoration(
        color: p.surface,
        borderRadius: BorderRadius.circular(widget.height / 2),
        boxShadow: [
          BoxShadow(
            color: Colors.black.withValues(alpha: p.dark ? 0.0 : 0.06),
            blurRadius: 24,
            offset: const Offset(0, 8),
          ),
        ],
      ),
      padding: const EdgeInsets.all(6),
      child: LayoutBuilder(
        builder: (context, box) {
          final width = box.maxWidth;
          final tab = width / widget.count;
          return GestureDetector(
            behavior: HitTestBehavior.opaque,
            // A quick tap chooses a tab. Holding a moment picks the selector
            // up: it swells, follows the finger, and the tab where it is let
            // go is chosen.
            onTapDown: (d) {
              final at = _toTab(d.localPosition.dx, width);
              _hold?.cancel();
              _hold = Timer(
                const Duration(milliseconds: 170),
                () => _pickUp(at),
              );
            },
            onTapUp: (d) {
              _hold?.cancel();
              if (_finger != null) {
                _letGo();
                return;
              }
              Buzz.pick();
              widget.onTap(_toTab(d.localPosition.dx, width).round());
            },
            onTapCancel: () => _hold?.cancel(),
            onHorizontalDragStart: (d) =>
                _pickUp(_toTab(d.localPosition.dx, width)),
            onHorizontalDragUpdate: (d) =>
                _pickUp(_toTab(d.localPosition.dx, width)),
            onHorizontalDragEnd: (_) => _letGo(),
            onHorizontalDragCancel: _letGo,
            child: Stack(
              // The selector may swing a little past the bar's edge while it
              // moves; it is drawn on a larger canvas so it is never cut.
              clipBehavior: Clip.none,
              children: [
                if (_shader != null)
                  Positioned(
                    left: -_BlobPainter.pad,
                    right: -_BlobPainter.pad,
                    top: -_BlobPainter.pad,
                    bottom: -_BlobPainter.pad,
                    child: CustomPaint(
                      painter: _BlobPainter(
                        shader: _shader!,
                        ink: p.fg,
                        dpr: MediaQuery.devicePixelRatioOf(context),
                        tab: tab,
                        x: _x,
                        v: _v,
                        trail: _trail,
                        time: _time + _seed,
                        grow: _grow,
                      ),
                    ),
                  ),
                Row(
                  children: [
                    for (var i = 0; i < widget.count; i++)
                      Expanded(
                        child: widget.segments != null
                            ? _Segment(
                                emoji: widget.segments![i].$1,
                                label: widget.segments![i].$2,
                                lit: (1 - (_x - i).abs()).clamp(0.0, 1.0),
                                palette: p,
                              )
                            : _TabItem(
                                icon: widget.items[i].$1,
                                label: widget.items[i].$2,
                                lit: (1 - (_x - i).abs()).clamp(0.0, 1.0),
                                palette: p,
                              ),
                      ),
                  ],
                ),
              ],
            ),
          );
        },
      ),
    );
  }
}

class _Segment extends StatelessWidget {
  const _Segment({
    required this.emoji,
    required this.label,
    required this.lit,
    required this.palette,
  });
  final String emoji, label;
  final double lit;
  final Palette palette;

  @override
  Widget build(BuildContext context) {
    final color = Color.lerp(palette.fg, palette.onFg, lit)!;
    return Center(
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 6),
        child: FittedBox(
          fit: BoxFit.scaleDown,
          child: Row(
            mainAxisSize: MainAxisSize.min,
            children: [
              Text(emoji, style: const TextStyle(fontSize: 20)),
              const SizedBox(width: 7),
              Text(
                label,
                style: TextStyle(
                  fontFamily: 'Inter',
                  fontSize: 16,
                  fontWeight: FontWeight.w700,
                  color: color,
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}

class _TabItem extends StatelessWidget {
  const _TabItem({
    required this.icon,
    required this.label,
    required this.lit,
    required this.palette,
  });
  final IconData icon;
  final String label;
  final double lit; // 1 when the selector sits right on it
  final Palette palette;

  @override
  Widget build(BuildContext context) {
    final color = Color.lerp(palette.muted, palette.onFg, lit)!;
    return Column(
      mainAxisAlignment: MainAxisAlignment.center,
      children: [
        Transform.scale(
          scale: 1 + 0.08 * lit,
          child: Icon(icon, color: color, size: 26),
        ),
        const SizedBox(height: 3),
        FittedBox(
          child: Text(
            label,
            style: TextStyle(
              fontFamily: 'Inter',
              fontSize: 12.5,
              fontWeight: FontWeight.w700,
              color: color,
            ),
          ),
        ),
      ],
    );
  }
}

class _BlobPainter extends CustomPainter {
  _BlobPainter({
    required this.shader,
    required this.ink,
    required this.dpr,
    required this.tab,
    required this.x,
    required this.v,
    required this.trail,
    required this.time,
    required this.grow,
  });
  final ui.FragmentShader shader;
  final Color ink;
  final double dpr, tab, x, v, trail, time;
  final double grow;

  /// How far past the bar the selector may be drawn.
  static const pad = 18.0;

  @override
  void paint(Canvas canvas, Size size) {
    var i = 0;
    void put(double value) => shader.setFloat(i++, value);
    final speed = v.abs().clamp(0.0, 12.0);
    final inner = size.height - 2 * pad; // the bar's own height
    // A capsule, like the iPhone's. Moving stretches it and flattens it a
    // little; at rest it is a clean, still capsule.
    const breathe = 0.0;
    final halfW = (tab / 2 - 3) * (1 + speed * 0.04 + breathe + 0.2 * grow);
    final halfH =
        (inner / 2 - 1) * (1 - speed * 0.015 - breathe * 0.4 + 0.34 * grow);
    final cx = pad + (x + 0.5) * tab;
    final cy = size.height / 2;
    put(size.width);
    put(size.height);
    put(ink.r);
    put(ink.g);
    put(ink.b);
    put(ink.a);
    put(1 / dpr);
    put(cx);
    put(cy);
    put(halfW);
    put(halfH);
    // A drop trails behind while it moves and melts back in when it stops,
    // so at rest the capsule is clean.
    final lag = (trail - x) * tab;
    put(cx + lag * 0.9);
    put(cy);
    put(inner * math.min(speed, 6) * 0.05);
    put(inner * 0.45);
    canvas.drawRect(Offset.zero & size, Paint()..shader = shader);
  }

  @override
  bool shouldRepaint(_BlobPainter old) => true;
}
