import 'package:flutter/material.dart';

/// The Freeward mark, drawn from brand/logo.svg: an 800 x 1022 cross with
/// rounded ends, rounded inner corners and a slit down the middle. Drawn as
/// shapes, so it is sharp at any size.
class Logo extends StatelessWidget {
  const Logo({super.key, required this.color, this.height = 48});
  final Color color;
  final double height;

  @override
  Widget build(BuildContext context) => CustomPaint(
    size: Size(height * 800 / 1022, height),
    painter: _LogoPainter(color),
  );
}

class _LogoPainter extends CustomPainter {
  _LogoPainter(this.color);
  final Color color;

  static final Path _mark = () {
    const r1 = Radius.circular(100), r2 = Radius.circular(88);
    final body = Path()
      ..moveTo(266.5, 100)
      ..arcToPoint(const Offset(366.5, 0), radius: r1)
      ..lineTo(433.5, 0)
      ..arcToPoint(const Offset(533.5, 100), radius: r1)
      ..lineTo(533.5, 141)
      ..arcToPoint(const Offset(621.5, 229), radius: r2, clockwise: false)
      ..lineTo(712, 229)
      ..arcToPoint(const Offset(800, 317), radius: r2)
      ..lineTo(800, 394)
      ..arcToPoint(const Offset(712, 482), radius: r2)
      ..lineTo(621.5, 482)
      ..arcToPoint(const Offset(533.5, 570), radius: r2, clockwise: false)
      ..lineTo(533.5, 922)
      ..arcToPoint(const Offset(433.5, 1022), radius: r1)
      ..lineTo(366.5, 1022)
      ..arcToPoint(const Offset(266.5, 922), radius: r1)
      ..lineTo(266.5, 570)
      ..arcToPoint(const Offset(178.5, 482), radius: r2, clockwise: false)
      ..lineTo(88, 482)
      ..arcToPoint(const Offset(0, 394), radius: r2)
      ..lineTo(0, 317)
      ..arcToPoint(const Offset(88, 229), radius: r2)
      ..lineTo(178.5, 229)
      ..arcToPoint(const Offset(266.5, 141), radius: r2, clockwise: false)
      ..close();
    final slit = Path()..addRect(const Rect.fromLTWH(380.5, 0, 39, 1022));
    return Path.combine(PathOperation.difference, body, slit);
  }();

  @override
  void paint(Canvas canvas, Size size) {
    canvas.scale(size.height / 1022);
    canvas.drawPath(
      _mark,
      Paint()
        ..color = color
        ..isAntiAlias = true,
    );
  }

  @override
  bool shouldRepaint(_LogoPainter old) => old.color != color;
}
