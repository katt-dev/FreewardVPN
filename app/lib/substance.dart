import 'dart:async';
import 'dart:math' as math;
import 'dart:ui' as ui;

import 'package:flutter/material.dart';
import 'package:flutter/scheduler.dart';
import 'package:flutter/services.dart';

import 'haptics.dart';

/// What the substance is doing.
///   boot       - the app is loading: the emoji pack's flowing substance
///   off        - the power sign in liquid metal, still and crisp
///   connecting - the sign melts into that substance, thrown outward first
///   on         - the drops gather into a solid disc with the power sign cut
///                out of it, like a pressed, lit button
///   failed     - a splash, then back to the power sign
enum Mood { boot, off, connecting, on, failed }

/// The random part of the look, made once per launch so every start is a
/// little different: wave phases, which way drops swirl, how fast.
final _launch = math.Random();
final _seed = List.generate(4, (_) => _launch.nextDouble() * math.pi * 2);

/// The substance of our emoji pack (webapp/loader.js): metaballs, the
/// first holding the centre, each on two slow waves per axis at unrelated
/// speeds, so their dance never repeats.
double _between(double low, double high) =>
    low + _launch.nextDouble() * (high - low);

({double size, double speed, double phase}) _wave(double reach) => (
  size: _between(0.5, 1) * reach,
  speed: _between(0.12, 0.42) * (_launch.nextBool() ? 1 : -1),
  phase: _between(0, math.pi * 2),
);

final _chaos = [
  // Few, large pieces: a big centre and four large drops around it.
  for (final (radius, reach) in const [
    (0.15, 0.0),
    (0.115, 0.22),
    (0.105, 0.25),
    (0.095, 0.28),
    (0.09, 0.3),
  ])
    (
      radius: radius,
      breathe: _between(0.3, 0.7),
      phase: _between(0, 6),
      x: [_wave(reach), _wave(reach)],
      y: [_wave(reach), _wave(reach)],
    ),
];

double _follow(
  List<({double size, double speed, double phase})> waves,
  double t,
) => waves.fold(
  0.0,
  (sum, w) => sum + math.sin(t * w.speed + w.phase) * w.size * 0.62,
);

/// Smoothly chases a target, like a soft spring.
class _Ease {
  _Ease(this.value);
  double value;
  void toward(double target, double dt, double rate) =>
      value += (target - value) * (1 - math.exp(-rate * dt));
}

/// A critically damped spring: starts gently, arrives gently, never
/// overshoots, so a change of shape has no jolt at either end.
class _Spring {
  _Spring(this.value);
  double value, _v = 0;
  void toward(double target, double dt, double stiffness) {
    final damping = 2 * math.sqrt(stiffness);
    // Small steps keep it smooth even when a frame comes late.
    for (var left = dt; left > 0; left -= 0.008) {
      final h = math.min(left, 0.008);
      _v += (stiffness * (target - value) - damping * _v) * h;
      value += _v * h;
    }
  }
}

enum _Body { power, swirl, orb }

_Body _bodyOf(Mood mood) => switch (mood) {
  Mood.boot || Mood.connecting => _Body.swirl,
  Mood.on => _Body.orb,
  Mood.off || Mood.failed => _Body.power,
};

class Substance extends StatefulWidget {
  const Substance({
    super.key,
    required this.mood,
    required this.ink,
    this.size = 300,
    this.load = 0,
    this.onTap,
  });

  final Mood mood;
  final Color ink;
  final double size;

  /// Traffic from 0 (quiet) to 1 (very fast); the open way reacts to it.
  final double load;
  final VoidCallback? onTap;

  @override
  State<Substance> createState() => _SubstanceState();
}

class _SubstanceState extends State<Substance>
    with SingleTickerProviderStateMixin {
  static ui.FragmentProgram? _program;
  ui.FragmentShader? _shader;
  late final Ticker _ticker;

  Duration _last = Duration.zero;
  double _time = 0, _splash = 9;
  // Ticks repaint only the shape, never rebuild the screen.
  final _frame = ValueNotifier<int>(0);
  double _stretchNotch = 0;
  late final _ease = {
    for (final b in _Body.values) b: _Spring(_bodyOf(widget.mood) == b ? 1 : 0),
  };
  // A touch throws a tongue of metal out in a random direction and gives
  // the body a small random turn, different every time.
  final _random = math.Random();
  double _pokeT = 9, _pokeAngle = 0, _pokeReach = 0.3, _pokeSize = 0.07;
  final _turn = _Spring(0);
  double _kickT = 9; // since the drops were thrown outward, in seconds
  final _load = _Ease(0);
  final _pull = _Ease(0);
  Offset _finger = Offset.zero; // in shape units, centre is zero, y up
  bool _held = false, _down = false;

  @override
  void initState() {
    super.initState();
    _ticker = createTicker(_tick)..start();
    _loadShader();
  }

  Future<void> _loadShader() async {
    _program ??= await ui.FragmentProgram.fromAsset('shaders/substance.frag');
    if (mounted) setState(() => _shader = _program!.fragmentShader());
  }

  @override
  void didUpdateWidget(Substance old) {
    super.didUpdateWidget(old);
    if (widget.mood == Mood.failed && old.mood != Mood.failed) _splash = 0;
    // Starting to connect throws the drops outward; they flow back together.
    if (_bodyOf(widget.mood) == _Body.swirl && _bodyOf(old.mood) != _Body.swirl)
      _kickT = 0;
    _wake();
  }

  void _tick(Duration now) {
    final dt = math.min((now - _last).inMicroseconds / 1e6, 0.05);
    _last = now;
    final target = _bodyOf(widget.mood);
    for (final e in _ease.entries) {
      // About a second to change shape; gathering into the lit disc takes
      // a little longer, as if the drops find their places.
      final stiffness = e.key == _Body.orb ? 14.0 : 22.0;
      e.value.toward(e.key == target ? 1 : 0, dt, stiffness);
    }
    _pokeT += dt;
    _kickT += dt;
    _turn.toward(0, dt, 30);
    // Traffic changes the drops slowly and only a little: about five
    // seconds to follow a jump, and at most about three times the calm pace.
    _load.toward(widget.load, dt, 0.4);
    _time += dt;
    _splash += dt / 0.9;
    _pull.toward(_held ? 1 : 0, dt, _held ? 10 : 7);
    _frame.value++;
    // Off and untouched, the sign does not move: stop ticking to save the
    // battery until something changes.
    final w = _weights;
    final resting =
        widget.mood != Mood.boot &&
        widget.mood != Mood.connecting &&
        widget.mood != Mood.on &&
        (1 - w.power).abs() < 1e-3 &&
        w.swirl < 1e-3 &&
        w.orb < 1e-3 &&
        _pokeT > 0.8 &&
        _splash > 1 &&
        _pull.value < 1e-3 &&
        _turn.value.abs() < 1e-3 &&
        !_held;
    if (resting) _ticker.stop();
  }

  /// Starts ticking again after a rest.
  void _wake() {
    if (_ticker.isActive) return;
    _last = Duration.zero;
    _ticker.start();
  }

  ({double power, double swirl, double orb}) get _weights {
    double of(_Body b) => _ease[b]!.value.clamp(0.0, 1.0);
    return (power: of(_Body.power), swirl: of(_Body.swirl), orb: of(_Body.orb));
  }

  void _poke() {
    _pokeT = 0;
    _pokeAngle = _random.nextDouble() * math.pi * 2;
    _pokeReach = 0.22 + _random.nextDouble() * 0.16;
    _pokeSize = 0.05 + _random.nextDouble() * 0.04;
    _turn._v +=
        (_random.nextBool() ? 1 : -1) * (0.6 + _random.nextDouble() * 0.8);
  }

  Offset _toShape(Offset local) {
    final half = widget.size / 2;
    final p = Offset(
      (local.dx - half) / widget.size,
      -(local.dy - half) / widget.size,
    );
    final d = p.distance;
    return d > 0.42 ? p / d * 0.42 : p;
  }

  void _drag(Offset local) {
    _finger = _toShape(local);
    final notch = (_finger.distance / 0.08).floorToDouble();
    if (notch != _stretchNotch) {
      _stretchNotch = notch;
      Buzz.stretch();
    }
  }

  @override
  void dispose() {
    _ticker.dispose();
    _frame.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return GestureDetector(
      onTapDown: widget.onTap == null
          ? null
          : (_) {
              Buzz.press();
              _poke();
              _wake();
              setState(() => _down = true);
            },
      onTapCancel: () => setState(() => _down = false),
      onTapUp: (_) => setState(() => _down = false),
      onTap: widget.onTap,
      onPanStart: (d) {
        _wake();
        _held = true;
        _down = false;
        _stretchNotch = 0;
        _drag(d.localPosition);
      },
      onPanUpdate: (d) => _drag(d.localPosition),
      onPanEnd: (_) {
        _held = false;
        if (_finger.distance > 0.1) Buzz.snap();
      },
      child: AnimatedScale(
        scale: _down ? 0.94 : 1,
        duration: const Duration(milliseconds: 360),
        curve: Curves.easeOutCubic,
        child: SizedBox.square(
          dimension: widget.size,
          child: _shader == null
              ? null
              : RepaintBoundary(
                  child: CustomPaint(
                    painter: _Painter(
                      this,
                      MediaQuery.devicePixelRatioOf(context),
                    ),
                  ),
                ),
        ),
      ),
    );
  }
}

class _Painter extends CustomPainter {
  _Painter(this.s, this.dpr) : super(repaint: s._frame);
  final _SubstanceState s;
  final double dpr;

  @override
  void paint(Canvas canvas, Size size) {
    final shader = s._shader!;
    final w = s._weights;
    final t = s._time;
    final ink = s.widget.ink;
    final side = math.min(size.width, size.height);
    var i = 0;
    void put(double v) => shader.setFloat(i++, v);
    void drop(double x, double y, double r) {
      put(x);
      put(y);
      put(r);
    }

    put(size.width);
    put(size.height);
    put(ink.r);
    put(ink.g);
    put(ink.b);
    put(ink.a);
    put(1 / (side * dpr));
    put(w.power);
    put(w.swirl);
    put(w.orb);

    // Off, the sign is still and only follows a pulling finger. On, the
    // disc sways, floats and breathes, slowly, so it feels alive.
    final pull = s._pull.value;
    final shift =
        s._finger * 0.2 * pull * w.power +
        Offset(0, 0.008 * math.sin(t * 0.8 + _seed[2])) * w.orb;
    final beat = 0.018 * w.orb * (0.5 + 0.5 * math.sin(t * 1.1));
    put(shift.dx);
    put(shift.dy);
    put(t * 0.4); // the swirl moves slowly and calmly
    put(beat);
    for (final v in _seed) {
      put(v);
    }

    put(0.075);
    put(
      s._turn.value +
          w.orb *
              (0.06 * math.sin(t * 0.55) + 0.03 * math.sin(t * 1.3 + _seed[3])),
    );

    // A touch: a tongue of metal shoots out in a random direction and
    // pulls back in, gently.
    final poke = s._pokeT < 0.8 ? math.sin(math.pi * s._pokeT / 0.8) : 0.0;
    final pokeAt = 0.16 + s._pokeReach * poke;
    drop(
      shift.dx + math.cos(s._pokeAngle) * pokeAt,
      shift.dy + math.sin(s._pokeAngle) * pokeAt,
      s._pokeSize * poke,
    );

    // Six drops: a splash after a failure, or the racing drops of the swirl,
    // which shrink away as it settles.
    final splash = s._splash;
    for (var k = 0; k < 6; k++) {
      if (splash < 1) {
        final a = k * math.pi / 3 + _seed[2];
        final reach = 0.42 * math.sin(math.pi * splash);
        drop(
          math.cos(a) * reach,
          math.sin(a) * reach,
          0.05 * math.sin(math.pi * splash),
        );
        continue;
      }
      drop(0, 0, 0);
    }

    // The finger's pull.
    drop(s._finger.dx, s._finger.dy, 0.07 * pull);

    // The chaos: the emoji pack's drops, a little livelier than on the
    // site, thrown outward for a moment when connecting starts.
    final ct = t * 1.5;
    final since = s._kickT / 1.3;
    final spread =
        1 + (since < 1 ? 0.75 * math.pow(math.sin(math.pi * since), 2) : 0);
    for (var k = 0; k < 9; k++) {
      if (k >= _chaos.length) {
        drop(0, 0, 0); // the shader has room for nine; unused ones are empty
        continue;
      }
      final d = _chaos[k];
      drop(
        _follow(d.x, ct) * spread,
        _follow(d.y, ct) * spread,
        d.radius * (1 + 0.14 * math.sin(ct * d.breathe + d.phase)),
      );
    }

    canvas.drawRect(Offset.zero & size, Paint()..shader = shader);
  }

  @override
  bool shouldRepaint(_Painter old) => true;
}

/// The page background: large slow blobs a shade lighter than the page,
/// placed differently on every launch.
class Lava extends StatefulWidget {
  const Lava({super.key, required this.color});
  final Color color;

  @override
  State<Lava> createState() => _LavaState();
}

class _LavaState extends State<Lava> with SingleTickerProviderStateMixin {
  static ui.FragmentProgram? _program;
  ui.FragmentShader? _shader;
  late final Ticker _ticker;
  double _time = 0;
  Duration _last = Duration.zero, _drawn = Duration.zero;
  final _frame = ValueNotifier<int>(0);
  // A weak phone: if frames come late for two seconds, the background stops
  // moving (it is the heaviest thing on screen) so everything else stays
  // smooth.
  double _slow = 0, _watched = 0;
  final _blobs = List.generate(
    6,
    (_) => (
      x: _launch.nextDouble(),
      y: _launch.nextDouble(),
      size: 0.22 + _launch.nextDouble() * 0.2,
      fx: 0.03 + _launch.nextDouble() * 0.05,
      fy: 0.03 + _launch.nextDouble() * 0.05,
      phase: _launch.nextDouble() * math.pi * 2,
    ),
  );

  @override
  void initState() {
    super.initState();
    _ticker = createTicker((now) {
      // The blobs barely move: twenty frames a second look the same and
      // cost a third.
      final gap = (now - _last).inMicroseconds / 1e6;
      _time += math.min(gap, 0.05);
      _last = now;
      if (gap > 0 && gap < 0.5) {
        _watched += gap;
        if (gap > 0.024) _slow += gap;
        if (_watched > 2) {
          if (_slow / _watched > 0.5) {
            _ticker.stop();
            return;
          }
          _watched = _slow = 0;
        }
      }
      if (now - _drawn >= const Duration(milliseconds: 50)) {
        _drawn = now;
        _frame.value++;
      }
    })..start();
    () async {
      _program ??= await ui.FragmentProgram.fromAsset('shaders/lava.frag');
      if (mounted) setState(() => _shader = _program!.fragmentShader());
    }();
  }

  @override
  void dispose() {
    _ticker.dispose();
    _frame.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    if (_shader == null) return const SizedBox.expand();
    return RepaintBoundary(
      child: CustomPaint(
        size: Size.infinite,
        painter: _LavaPainter(
          this,
          widget.color,
          MediaQuery.devicePixelRatioOf(context),
        ),
      ),
    );
  }
}

class _LavaPainter extends CustomPainter {
  _LavaPainter(this.s, this.color, this.dpr) : super(repaint: s._frame);
  final _LavaState s;
  final Color color;
  final double dpr;

  @override
  void paint(Canvas canvas, Size size) {
    final shader = s._shader!;
    final time = s._time;
    final blobs = s._blobs;
    var i = 0;
    void put(double v) => shader.setFloat(i++, v);
    put(size.width);
    put(size.height);
    put(color.r);
    put(color.g);
    put(color.b);
    put(color.a);
    put(1 / dpr);
    final side = math.min(size.width, size.height);
    for (final b in blobs) {
      // Each blob drifts on its own slow loop and never leaves the page.
      final x =
          0.5 +
          (b.x - 0.5) * 0.9 +
          0.32 * math.sin(time * b.fx * 2 * math.pi + b.phase);
      final y =
          0.5 +
          (b.y - 0.5) * 0.9 +
          0.28 * math.cos(time * b.fy * 2 * math.pi + b.phase * 1.3);
      put(x * size.width);
      put(y * size.height);
      put(b.size * side);
    }
    canvas.drawRect(Offset.zero & size, Paint()..shader = shader);
  }

  @override
  bool shouldRepaint(_LavaPainter old) => old.color != color || old.dpr != dpr;
}
