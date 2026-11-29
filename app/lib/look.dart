import 'dart:ui' as ui;

import 'package:flutter/material.dart';

import 'haptics.dart';

/// One black and white look, the same as the logo and the Mini App.
class Palette {
  const Palette._(this.dark);
  final bool dark;

  static const light = Palette._(false);
  static const night = Palette._(true);
  static Palette of(BuildContext context) =>
      Theme.of(context).brightness == Brightness.dark ? night : light;

  Color get bg => dark ? const Color(0xFF0E0E10) : const Color(0xFFF2F2F6);
  Color get surface => dark ? const Color(0xFF18181C) : const Color(0xFFFFFFFF);

  /// The living background's blobs: a shade off the page, never the colour
  /// of the cards, so cards always stand out.
  Color get blob => dark ? const Color(0xFF141417) : const Color(0xFFE9E9EF);
  Color get soft => dark ? const Color(0xFF26262C) : const Color(0xFFE4E4EA);
  Color get fg => dark ? const Color(0xFFFFFFFF) : const Color(0xFF0E0E10);
  Color get muted => dark ? const Color(0xFF92929B) : const Color(0xFF6D6D75);
  Color get onFg => dark ? const Color(0xFF0E0E10) : const Color(0xFFFFFFFF);
  Color get good => dark ? const Color(0xFF37C978) : const Color(0xFF1F9D55);
  Color get bad => dark ? const Color(0xFFFF6B62) : const Color(0xFFD6453D);
}

ThemeData themeFor(Brightness b) {
  final p = b == Brightness.dark ? Palette.night : Palette.light;
  return ThemeData(
    brightness: b,
    fontFamily: 'Inter',
    scaffoldBackgroundColor: p.bg,
    colorScheme: ColorScheme.fromSeed(
      seedColor: p.fg,
      brightness: b,
      surface: p.bg,
    ),
    splashFactory: NoSplash.splashFactory,
    highlightColor: Colors.transparent,
    textTheme: TextTheme(
      displaySmall: TextStyle(
        fontSize: 34,
        fontWeight: FontWeight.w800,
        letterSpacing: -1.2,
        color: p.fg,
      ),
      titleLarge: TextStyle(
        fontSize: 24,
        fontWeight: FontWeight.w700,
        letterSpacing: -0.5,
        color: p.fg,
      ),
      titleMedium: TextStyle(
        fontSize: 19,
        fontWeight: FontWeight.w600,
        letterSpacing: -0.2,
        color: p.fg,
      ),
      bodyLarge: TextStyle(fontSize: 18, height: 1.35, color: p.fg),
      bodyMedium: TextStyle(fontSize: 16, height: 1.35, color: p.muted),
    ),
  );
}

/// Russian or English, chosen by the phone.
bool get ru => ui.PlatformDispatcher.instance.locale.languageCode == 'ru';
String tr(String r, String e) => ru ? r : e;

/// The one button style of the app: a pill that sinks under the finger.
class Pill extends StatefulWidget {
  const Pill(
    this.text, {
    super.key,
    this.onTap,
    this.primary = true,
    this.icon,
    this.busy = false,
  });
  final String text;
  final VoidCallback? onTap;
  final bool primary, busy;
  final IconData? icon;

  @override
  State<Pill> createState() => _PillState();
}

class _PillState extends State<Pill> {
  bool _down = false;

  @override
  Widget build(BuildContext context) {
    final p = Palette.of(context);
    final bg = widget.primary ? p.fg : p.surface;
    final fg = widget.primary ? p.onFg : p.fg;
    return GestureDetector(
      onTapDown: (_) {
        if (widget.onTap != null && !widget.busy) Buzz.press();
        setState(() => _down = true);
      },
      onTapUp: (_) => setState(() => _down = false),
      onTapCancel: () => setState(() => _down = false),
      onTap: widget.busy ? null : widget.onTap,
      child: AnimatedScale(
        scale: _down ? 0.96 : 1,
        duration: const Duration(milliseconds: 260),
        curve: Curves.easeOutBack,
        child: AnimatedContainer(
          duration: const Duration(milliseconds: 250),
          height: 64,
          alignment: Alignment.center,
          decoration: BoxDecoration(
            color: widget.onTap == null ? p.soft : bg,
            borderRadius: BorderRadius.circular(32),
          ),
          child: AnimatedSwitcher(
            duration: const Duration(milliseconds: 250),
            child: widget.busy
                ? SizedBox.square(
                    key: const ValueKey('busy'),
                    dimension: 22,
                    child: CircularProgressIndicator(
                      strokeWidth: 2.4,
                      color: fg,
                    ),
                  )
                : Row(
                    key: ValueKey(widget.text),
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      if (widget.icon != null) ...[
                        Icon(widget.icon, color: fg, size: 24),
                        const SizedBox(width: 10),
                      ],
                      Text(
                        widget.text,
                        style: TextStyle(
                          color: fg,
                          fontSize: 19,
                          fontWeight: FontWeight.w700,
                          fontFamily: 'Inter',
                        ),
                      ),
                    ],
                  ),
          ),
        ),
      ),
    );
  }
}

/// A rounded block on the surface colour.
class Card2 extends StatelessWidget {
  const Card2({
    super.key,
    required this.child,
    this.onTap,
    this.padding = const EdgeInsets.all(18),
  });
  final Widget child;
  final VoidCallback? onTap;
  final EdgeInsets padding;

  @override
  Widget build(BuildContext context) {
    final p = Palette.of(context);
    return Material(
      color: p.surface,
      borderRadius: BorderRadius.circular(22),
      child: InkWell(
        borderRadius: BorderRadius.circular(22),
        onTap: onTap,
        child: Padding(padding: padding, child: child),
      ),
    );
  }
}

/// Set by still previews (screenshots), which do not run animations.
bool riseDone = false;

/// Things slide up and fade in one after another when a screen opens.
class Rise extends StatelessWidget {
  const Rise({super.key, required this.child, this.order = 0});
  final Widget child;
  final int order;

  @override
  Widget build(BuildContext context) {
    return TweenAnimationBuilder<double>(
      tween: Tween(begin: riseDone ? 1 : 0, end: 1),
      duration: Duration(milliseconds: 520 + order * 70),
      curve: Interval(
        order * 0.08 / (1 + order * 0.08),
        1,
        curve: Curves.easeOutCubic,
      ),
      builder: (context, t, child) => Opacity(
        opacity: t,
        child: Transform.translate(
          offset: Offset(0, 24 * (1 - t)),
          child: child,
        ),
      ),
      child: child,
    );
  }
}

/// Anything that sinks a little under the finger and answers with a tap.
class Pressable extends StatefulWidget {
  const Pressable({super.key, required this.child, this.onTap});
  final Widget child;
  final VoidCallback? onTap;

  @override
  State<Pressable> createState() => _PressableState();
}

class _PressableState extends State<Pressable> {
  bool _down = false;

  @override
  Widget build(BuildContext context) => GestureDetector(
    behavior: HitTestBehavior.opaque,
    onTapDown: widget.onTap == null
        ? null
        : (_) {
            Buzz.press();
            setState(() => _down = true);
          },
    onTapUp: (_) => setState(() => _down = false),
    onTapCancel: () => setState(() => _down = false),
    onTap: widget.onTap,
    child: AnimatedScale(
      scale: _down ? 0.97 : 1,
      duration: const Duration(milliseconds: 220),
      curve: Curves.easeOutBack,
      child: widget.child,
    ),
  );
}

/// A rounded block of rows, with soft lines between them.
class Group extends StatelessWidget {
  const Group({super.key, required this.children});
  final List<Widget> children;

  @override
  Widget build(BuildContext context) {
    final p = Palette.of(context);
    final rows = <Widget>[];
    for (var i = 0; i < children.length; i++) {
      if (i > 0)
        rows.add(
          Divider(
            height: 1,
            thickness: 1,
            indent: 74,
            endIndent: 18,
            color: p.soft,
          ),
        );
      rows.add(children[i]);
    }
    return Container(
      decoration: BoxDecoration(
        color: p.surface,
        borderRadius: BorderRadius.circular(26),
      ),
      clipBehavior: Clip.antiAlias,
      child: Column(children: rows),
    );
  }
}

/// One row: an icon in a soft rounded square, words, and a chevron or a
/// control on the right.
class Tile extends StatelessWidget {
  const Tile({
    super.key,
    required this.icon,
    required this.title,
    this.sub,
    this.onTap,
    this.trailing,
  });
  final IconData icon;
  final String title;
  final String? sub;
  final VoidCallback? onTap;
  final Widget? trailing;

  @override
  Widget build(BuildContext context) {
    final p = Palette.of(context);
    final text = Theme.of(context).textTheme;
    return Pressable(
      onTap: onTap,
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 14),
        child: Row(
          children: [
            Container(
              width: 42,
              height: 42,
              decoration: BoxDecoration(
                color: p.soft,
                borderRadius: BorderRadius.circular(14),
              ),
              child: Icon(icon, color: p.fg, size: 22),
            ),
            const SizedBox(width: 16),
            Expanded(
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text(title, style: text.titleMedium?.copyWith(fontSize: 17)),
                  if (sub != null)
                    Text(sub!, style: text.bodyMedium?.copyWith(fontSize: 14)),
                ],
              ),
            ),
            trailing ??
                (onTap == null
                    ? const SizedBox()
                    : Icon(Icons.chevron_right_rounded, color: p.muted)),
          ],
        ),
      ),
    );
  }
}
