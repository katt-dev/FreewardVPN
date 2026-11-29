# Two Moscow entries

Russian destinations leave through the Moscow entry itself. Foreign destinations
continue from that entry to the selected foreign exit. Adding an equivalent
entry must preserve both parts of this routing; it is not another country.

`servers.json` entries with the same nonempty `entry_group` serve the same set
of countries and the same plan tier. Give each a unique `name` for its Ward agent
registration, but use matching `ports` labels, including `443` for the main
country. The main country is counted once, and entry groups are counted once in
plan prices. Register every entry in `ward-nodes.json` with its verified SSH host
key. Keys must exist on every entry before adding it to subscriptions.

## Happ

When the user agent contains `Happ`, grouped entries produce an Xray JSON array.
The first item is Auto, followed by one item per country with both Moscow
paths. Country routing remains on the servers; no direct-to-foreign route is
added to the client.

The selected profile probes both complete paths through Google's generate_204
endpoint concurrently, with a 5-second
pause between rounds. Xray's ordinary observatory bounds each HTTP probe to
5 seconds. A failed path can therefore take up to roughly 10 seconds to be
excluded, depending on timing and network behavior; this is not instantaneous.

For a manually selected country, `leastLoad` uses the observed response time. Each device has a stable preferred
entry, spread by its ID, and the other entry carries a 1.5x latency cost
(`costs.value=2.25`, because Xray applies the square root). With similar response
times devices stay evenly distributed; a materially slower or failed preferred
entry loses to its peer. This limits switching due to tiny ping differences.
It measures the effect of congestion on requests, not server CPU or bandwidth
utilization. A recovered entry can participate after a successful check.

If neither path meets the 800 ms quality threshold, an internal loopback uses
`leastPing` to try a slower but available path. Initial connections use the
preferred entry until observations arrive. Both paths are already in the
profile, so detecting an entry failure does not need a subscription refresh.
Existing connections on the failed machine may still need retrying; do not
promise zero packet loss or instantaneous recovery.

Happ must fetch the updated subscription at least once to receive these profiles.
New countries and additional entries still need subscription refresh. Happ's
existing hourly and on-open update settings remain enabled; there is no
server-initiated push channel in the documented subscription API. Actual import,
background behavior and battery use must also be checked on a real phone.

Other clients keep the ordinary share-link format and receive one healthy entry
per group, selected consistently from their device ID. Their entry can change
on subscription refresh; this is not an in-session automatic failover guarantee.

## Validation and operations

`entry_groups_test.go` checks country counts, stable distribution and removal of
failed entries. `entry_profiles_test.go` checks the actual Happ HTTP response,
country grouping and retention of backup paths. The optional environment
variable `FREEWARD_XRAY_TEST_DIR` writes `balanced.json` from that response for
`xray run -test`. Test interruption and recovery with temporary local forwarding
relays; never stop a production entry to test failure.

Changing subscription generation requires restarting only `freeward-bot`.
Do not restart an existing `ward-xray`. Preserve backups of both fleet JSON files
and the old bot binary before deployment; rollback restores all three together.
## Deployment on 2026-11-17

Both entries are registered and the live bot serves three Happ country profiles,
with both Moscow addresses in each profile. All three generated profiles were
validated by Xray after deployment; the ordinary subscription still has three
share links on one assigned entry. Both Moscow configurations retain local
Russian-domain and Russian-IP exits. The original entry's Xray was not restarted.

Controlled tests from Moscow passed 100/100 requests across normal operation,
first-entry interruption, recovery, and second-entry interruption. Interruptions
were simulated on temporary local relays, never on production Xray services.
Earlier tests against Cloudflare had sporadic timeouts, and burst sampling was
too slow to exclude a failed path; the final implementation uses the ordinary
parallel observatory and Google's generate_204. These controlled checks are not
an on-device Happ import or mobile-network stability test.

Deployment backup: `/opt/freeward-data/entry2-backup-20261117-105250` on the bot
host. `/root/ward-entry2-deploy.py` contains the deployment checks and rollback.
The first deployment attempt exposed an ownership error and was rolled back;
the successful deployment preserves the `freeward:freeward` ownership and mode
of both fleet files. `shutil.copy2` does not preserve owners: any future restore
must explicitly restore ownership before starting the bot.

## Auto profile, added 2026-11-17

The first Happ item is **⚡ Автовыбор** in Russian and **⚡ Auto** in English.
Its description is localized too: «Все страны · самый быстрый доступный маршрут»
or «All countries · fastest available route». Language follows the existing
subscription request language, falling back to the account language.

Auto contains all six available paths (three countries through two Moscow
entries), with unique outbound tags. Its `leastPing` strategy chooses the path
with the lowest currently observed end-to-end response time, without the
country profiles' preferred-entry latency cost. It uses the same 5-second
parallel observatory. New connections follow the current selection; open
connections are not forcibly moved. Country-specific profiles remain below it
and preserve their chosen country. Auto is not another billable country and
is not fabricated as a raw VLESS endpoint for clients that cannot read Xray JSON.

`auto_profile_test.go` checks completeness, unique tags, minimum-ping strategy,
manual-country isolation, order and both languages. All four live profiles were
accepted by Xray; live traffic through Auto reached Google's generate_204 and
Yandex. Both localized names/descriptions were checked in the live HTTP response.
The actual Happ screen still needs on-device verification.

Initial pre-Auto bot binary backup:
`/opt/freeward/freeward-bot.pre-auto-20261117-110052`.
The earlier `/root/ward-entry2-deploy.py` verifier is historical: it expects
three country profiles. It must account for the new first Auto item before
being reused. No fleet data or VPN services were changed for this release.

## Subscription language

The bot/account language is authoritative for subscription names, Auto metadata
and Happ headers. A conflicting Accept-Language from the VPN client no longer
overrides it. The same subscription URL immediately returns the selected account
language on its next fetch. Content-Language identifies it and Cache-Control:
no-store prevents HTTP caches from serving the previous language. Already
imported Happ profiles still require a client subscription refresh; no push
update of the client screen is claimed. subscription_language_test.go verifies
the bot buttons ru -> en -> ru with an opposite phone language for JSON and raw
subscriptions, including preservation of the subscription token.
## Follow-up prepared, not deployed (2026-11-17)

The subscription now follows bot language in production (the binary-language
release was deployed and checked). The next local release additionally carries
the bot language in Mini App/status/document links, keeps setup/payment pages in
the account language, shares a non-secret two-letter website preference, and
refreshes the Mini App language when it regains focus. Standalone public visits
without account context use that preference or browser language.

Device controls are reorganized: matching numbers on the list and device card;
setup/rename/share on the device card; phone access, key reissue and deletion on
a separate dev_manage:<slot> page. Existing confirmation/ownership checks and
subscription data are retained. The full Go suite and go vet passed; Node tests
passed for website language priority, persistence and links. Built binary:
%TEMP%/freeward-bot-site-devices. These website/device changes are NOT live yet.

Deployment and Incy investigation are blocked by current network access:
SSH to all four known nodes closes before key exchange; HTTPS to the public
service and official Incy documentation fails TLS; connected web search also
fails transport. No VPN services were restarted while troubleshooting this.
User reports Incy iOS imports the subscription but reports 404/server unavailable
when connecting. Exact error/screenshot and app version are still needed;
no speculative Incy patch has been applied. Investigate actual requests/config
once connectivity is restored. For read-only live Happ checks use a user-agent
like "FreewardCheck Happ", which selects JSON without registering an artificial
phone via phoneFrom; avoid plain "Happ" on a real user's subscription.
## Latest pending package: Incy and minimal subtitles

The not-yet-deployed package also recognizes Incy user agents for the dynamic
Xray JSON response. Previously only Happ received the Auto profile, while Incy
received the three raw country links. Tests now cover subscription language for
both user agents and preserve ordinary raw-link output for other clients.
Auto subtitles are "Минимальный пинг" / "Lowest ping"; country subtitles use the
localized country name without its flag or city. All Go tests and go vet passed.
The current Linux build is %TEMP%/freeward-bot-pending and includes the prepared
website-language and device-menu changes too. These additions are not live.

Incy on-device JSON import/connection and the reported 404 remain unverified.
Official Incy documentation was unreachable during this work. The existing
computer has a live Happ Tunnel interface and local Xray listeners, but HTTP,
HTTPS and SSH traffic all fail, including a direct request through its SOCKS
listener. No PC VPN setting or running tunnel was changed. Restoring network
access is needed to deploy and continue server-side diagnosis.
## Follow-up deployed, 2026-11-17

Network access returned after the owner confirmed switching/disabling the PC VPN.
The complete pending build is now deployed, with binary backup
/opt/freeward/freeward-bot.pre-pending-20261117-120852. Live checks verified an Incy
user-agent receives four JSON profiles including Auto with six routes, all four
profiles pass xray run -test, short subtitles are present, language.js is served,
setup pages follow account language against a conflicting browser header, and
legacy subscriptions retain three raw country links. Site language and the new
numbered device cards/access screen are live. No VPN node was restarted.

Official Incy full-Xray support was confirmed at
https://docs.incy.cc/full-xray-config/ (arrays, inbounds, balancers, observatory).
The reported 404 has a concrete candidate: the owner's own account has a blocked
Incy install on iPhone 15 Pro / iOS 27.2.1, device slot d1. notePhone deliberately
returns HTTP 404 for blocked installs. Owner confirmation of that phone and
restoring its access has been requested and is PENDING; no block has been lifted.
Other users' identities/keys were not printed. Only this specific install should
be unblocked if confirmed. Stop the bot before any external users.txt edit,
back up the file, preserve freeward ownership/mode and all other records, then
restart only the bot. Do not reissue or remove other device keys.
## Confirmed Incy access restored

Owner explicitly confirmed that the blocked iPhone 15 Pro / iOS 27.2.1 Incy
install on d1 is theirs and requested restoring access. Only that blocked flag
was cleared while the bot was stopped; all keys, tokens and other blocks were
preserved. Backup: /opt/freeward-data/users.txt.before-incy-unblock-20261117-122453.
The bot serializes false blocked flags with omitempty, so verification must use
.get('blocked', False), not require the field to exist. Phone connection needs
an Incy subscription refresh to retrieve the current key/profile after the prior
block. No VPN node restart was needed.