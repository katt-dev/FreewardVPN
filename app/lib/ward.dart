import 'dart:convert';

import 'vpn.dart';

/// Ward: how the Freeward apps connect. It is not a new cipher (nobody should
/// trust home-made cryptography); it is a layer around proven Xray pieces
/// that makes the connection hard to break:
///
///  * every way to the servers from the subscription is open at once, and a
///    balancer sends traffic down the one that answers fastest right now;
///  * each way is checked every few seconds through the tunnel itself, so a
///    way that the network starts to block or slow is dropped within
///    seconds and traffic moves to another, without the person noticing;
///  * if every check fails, traffic still goes down the person's chosen way
///    instead of stopping;
///  * TCP keepalives hold mobile network connections open, so the tunnel
///    does not go quiet and die when the phone sleeps;
///  * site names are not looked up on the phone (no DNS leak, no poisoned
///    answers): the server resolves them.
///
/// The ways themselves are VLESS with Reality to our Moscow relay, which
/// carries traffic to the exit servers; see docs/ward.md.
class Ward {
  Ward._();

  static const balancer = 'ward';

  /// Browsers a way can look like, the most common first. A look the network
  /// blocks is simply dropped by the balancer (the owner once saw Chrome's
  /// fail), and until the first checks answer, the server's own look, known
  /// to pass, carries the traffic.
  static const looks = ['chrome', 'firefox', 'safari', 'edge'];

  /// One Xray configuration with every server as a way. [first] is the way
  /// to prefer (the person's choice, or null for automatic).
  static String config(List<Server> servers, {Server? first}) {
    if (servers.isEmpty) throw ArgumentError('no servers');
    final ordered = [
      if (first != null) first,
      ...servers.where((s) => s.share != first?.share),
    ];
    final base = jsonDecode(ordered.first.config()) as Map<String, dynamic>;
    final ways = <Map<String, dynamic>>[];
    var safe = 'ward-0-0'; // the first server's own look: the fallback
    for (var i = 0; i < ordered.length; i++) {
      final full = jsonDecode(ordered[i].config()) as Map<String, dynamic>;
      final proxy = (full['outbounds'] as List)
          .cast<Map<String, dynamic>>()
          .firstWhere((o) => o['tag'] == 'proxy');
      final own =
          (proxy['streamSettings'] as Map?)?['realitySettings']?['fingerprint']
              as String?;
      final order = [...looks];
      if (own != null && own.isNotEmpty && !order.contains(own)) {
        order.insert(0, own);
      }
      if (i == 0 && own != null && order.contains(own)) {
        safe = 'ward-0-${order.indexOf(own)}';
      }
      for (var j = 0; j < order.length; j++) {
        final way = jsonDecode(jsonEncode(proxy)) as Map<String, dynamic>;
        way['tag'] = 'ward-$i-$j';
        final stream =
            (way['streamSettings'] as Map?)?.cast<String, dynamic>() ?? {};
        final reality = (stream['realitySettings'] as Map?)
            ?.cast<String, dynamic>();
        if (reality != null) {
          reality['fingerprint'] = order[j];
          stream['realitySettings'] = reality;
        } else if (j > 0) {
          break; // without Reality there is no look to vary
        }
        stream['sockopt'] = {
          ...?(stream['sockopt'] as Map?)?.cast<String, dynamic>(),
          'tcpKeepAliveIdle': 30,
          'tcpKeepAliveInterval': 15,
          'tcpNoDelay': true,
        };
        way['streamSettings'] = stream;
        ways.add(way);
      }
    }
    return jsonEncode({
      'log': {'loglevel': 'warning', 'access': 'none'},
      'inbounds': base['inbounds'],
      'outbounds': [
        ...ways,
        {'tag': 'direct', 'protocol': 'freedom'},
        {'tag': 'block', 'protocol': 'blackhole'},
      ],
      'dns': base['dns'],
      // Checks every way through the tunnel itself, a few times in a row,
      // and keeps the latest answers to choose by.
      'burstObservatory': {
        'subjectSelector': ['ward-'],
        'pingConfig': {
          'destination': 'https://www.gstatic.com/generate_204',
          'interval':
              '15s', // often enough to notice, rare enough for the battery
          'sampling': 2,
          'timeout': '4s',
        },
      },
      'routing': {
        // Names go to the server as they are; nothing is looked up here.
        'domainStrategy': 'AsIs',
        'balancers': [
          {
            'tag': balancer,
            'selector': ['ward-'],
            'strategy': {'type': 'leastPing'},
            'fallbackTag': safe,
          },
        ],
        'rules': [
          {'type': 'field', 'network': 'tcp,udp', 'balancerTag': balancer},
        ],
      },
    });
  }
}
