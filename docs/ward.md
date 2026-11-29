# Ward

Ward is how the Freeward apps connect. It is not a new protocol and not a
new cipher: home-made cryptography is the fastest way to get caught or
broken. Ward is a layer around proven Xray parts (VLESS, Reality, Vision)
that makes the connection hard to disrupt and quick to recover.

Code: `app/lib/ward.dart`, tests: `app/test/ward_test.dart`.

## What Ward does now (v1, in all apps)

- **Many ways at once.** Every server in the subscription becomes a way, and
  every way exists in four browser looks (Chrome first, then Firefox,
  Safari, Edge). Two servers give eight ways.
- **Keeps the fastest working way.** A balancer sends traffic down the way
  that answers fastest. Each way is checked through the tunnel itself every
  15 seconds (twice in a row). A way the network drops or slows down stops
  answering and is dropped; new connections go to another way at once.
- **Safe start.** Until the first checks answer, traffic goes down the
  server's own look (Firefox), which is known to pass. Chrome is tried
  because it is the most common browser; if the network drops it, Ward
  simply stops using it.
- **Reconnects by itself.** If the tunnel drops without the person asking
  (network change, sleep, core crash), the app connects again after 2, 5,
  10 and then every 30 seconds. A deliberate stop (the button, the Android
  notification, the Dynamic Island) is told apart and never undone.
- **Always on (iPhone, VPN mode).** iOS itself keeps the tunnel up and
  brings it back after drops and restarts.
- **Holds mobile connections.** TCP keepalives stop mobile networks from
  silently dropping idle connections.
- **No DNS on the phone.** Site names go to the server as they are
  (`domainStrategy: AsIs`), so nothing depends on the provider's DNS and
  wrong answers do not matter.
- A server picked by hand is used alone (with its four looks); only Auto
  moves between countries.

## How it differs from a plain link (Reality TCP, XHTTP, ...)

A plain link in Happ or any client is **one** way. If the network drops
that way, or that browser look, or that port, the connection is gone until
the person notices and picks another server by hand.

Ward does not replace those transports, it **uses several at once** and
watches them. The comparison is therefore about availability, not about
raw speed:

| | Plain link | Ward v1 |
|---|---|---|
| Speed and ping once connected | the transport's own | the same (no extra layer on the data) |
| One way blocked | no internet until fixed by hand | moves on by itself |
| Browser look blocked | no internet | moves on to another look |
| Network change, sleep | often has to be reconnected by hand | reconnects by itself |
| Picking a server | by hand | Auto picks the fastest that works |

What is **measured** so far (on the owner's PC, which itself runs another
VPN, so these show that Ward works, not how it fares on filtered networks):

- With the first way deliberately broken (as if the path dropped), the first answer
  came after 0.1 to 0.6 seconds and 30 of 30 requests went through.
- Each way separately: Amsterdam 5/5, ~100 ms; Helsinki 5/5, ~250 ms.

Percentages against XHTTP or others **are not claimed**: they can only be
measured from the target networks without another VPN. The app has a
"Проверка связи" button in Settings (ping, Mbit/s, steadiness) for exactly
that: run it on mobile data and on home Wi-Fi.

## Next (v2, needs SSH access to the Moscow entry)

1. **Our own site for Reality.** Today Reality pretends to be ya.ru on a
   HOSTKEY address; strict traffic filtering can notice the name and the address do not
   belong together. A small real site on our domain, with a real
   certificate, on the entry makes name, address and certificate match.
2. **Both countries on port 443.** 8443 is an unusual port.
3. **Direct ways to the exits** as spares for when the Moscow entry is
   down (they may be unreachable inside Russia but work elsewhere).

(An earlier plan to add XHTTP as a second kind of way was dropped: in
testing it proved unreliable, so Ward sticks to the Reality ways above.)

Rollout rule: new inbounds go next to the old ones, are tested, and only
then are clients moved. Existing connections are never cut.
