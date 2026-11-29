import 'package:flutter/services.dart';

/// Every touch the phone gives back, in one place, so they feel like one
/// family. On an iPhone these play on the Taptic Engine; on Android on the
/// phone's vibration motor. Patterns are short taps with pauses between them.
class Buzz {
  Buzz._();

  static bool _busy = false;

  /// Plays taps with pauses (in milliseconds) between them. A new pattern
  /// does not start over one already playing, so they never pile up.
  static Future<void> _play(List<Object> steps) async {
    if (_busy) return;
    _busy = true;
    try {
      for (final step in steps) {
        if (step is int) {
          await Future.delayed(Duration(milliseconds: step));
        } else {
          await (step as Future<void> Function())();
        }
      }
    } finally {
      _busy = false;
    }
  }

  static const _light = HapticFeedback.lightImpact;
  static const _medium = HapticFeedback.mediumImpact;
  static const _heavy = HapticFeedback.heavyImpact;
  static const _tick = HapticFeedback.selectionClick;

  /// A finger lands on something that can be pressed.
  static void press() => _light();

  /// A tab, a choice, a switch.
  static void pick() => _tick();

  /// The connect button: a firm push.
  static void push() => _medium();

  /// The ring closes: two beats, like a heart.
  static void connected() => _play([_heavy, 110, _medium, 380, _light]);

  /// Switched off: a soft fall from strong to light.
  static void disconnected() => _play([_medium, 70, _light, 70, _tick]);

  /// It did not work: three quick firm knocks.
  static void failed() => _play([_heavy, 90, _heavy, 90, _heavy]);

  /// Loading is done and the drop settles into its place.
  static void landed() => _play([_light, 60, _medium, 140, _light]);

  /// The drop stretches under the finger, one click per notch.
  static void stretch() => _tick();

  /// The stretched drop snaps back.
  static void snap() => _play([_medium, 50, _tick]);

  /// Money or a gift went through.
  static void success() => _play([_light, 70, _medium, 70, _heavy]);

  /// A small "no": something is not available.
  static void deny() => _play([_light, 80, _light]);
}
