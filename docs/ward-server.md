# Ward Server

Our own server side instead of the 3x-ui panel.

## Why

- **Nothing to find from outside.** 3x-ui keeps a login page and a
  subscription port open (Moscow: 29479 and 2096, Finland: 21495 and 2096,
  Amsterdam likewise). Scanners recognise them, and a recognised panel marks
  the address as a VPN however well the traffic itself is disguised. Ward
  Server leaves only 443 (and SSH) open.
- **No restarts.** In 3x-ui a routing change restarts Xray and drops every
  connection. Xray's own API adds and removes users, inbounds and routing
  rules while it runs (`xray api adu/rmu/adi/rmi/adrules/rmrules`, checked on
  Xray 26.10.21).
- **One brain.** The bot already knows every person, key and expiry date. It
  becomes the only source of truth and the servers just run Xray.
- **Everything in git.** Server configuration is generated from templates in
  this repository, so every change can be reviewed and rolled back.

## How

- On each server: plain Xray under systemd (`ward-xray.service`), with the
  API listening on 127.0.0.1 only. No web server, no panel.
- The bot reaches the API through its SSH connection (the deploy key) and
  runs `xray api ...` there. Nothing new is opened to the internet.
- The bot renders the whole configuration (inbounds, exits, routing, the
  users) from `deploy/ward/*.json` templates, pushes it on changes that need
  a new file, and uses the API for everyday changes (a new key, an expired
  key, a new way for Ward).
- Expiry: the bot removes expired keys itself (3x-ui used to).
- Traffic and who is online: `statsquery` and `statsgetallonlineusers`.
- Subscriptions are served by the bot (as for the app already), so the
  panel's subscription port can close.

## Order (every step leaves the old one working)

1. Code in the bot: a `Node` that does everything the panel client does,
   with tests against a fake server. Nothing changes on the servers.
2. Finland (an exit; nobody connects to it directly): run Ward Server, move
   its keys, switch 443 from 3x-ui to Ward Server (about one second of
   reconnect for the Moscow relay), watch, then remove 3x-ui.
3. Moscow entry: the same, at a time the owner chooses, then add the new
   Ward ways (own site for Reality) without any restart.
4. Amsterdam.

Rollback at any step: start 3x-ui again (it is only stopped, not removed,
until the step is proven).

## Status (2026-11-11)

- All three servers run Ward Server; 3x-ui is stopped (not removed) on each.
  Rollback on a server: `bash /root/ward/rollback-node.sh`, then take it out
  of `ward-nodes.json` in the bot's data folder and restart the bot.
- The Moscow entry has no panel subscription any more: its line in
  `servers.json` holds its own `vless://` lines, one per way.
- XHTTP ways were dropped: they proved unreliable, so the bot filters any
  `type=xhttp` line out of every subscription. To take them off a server too,
  remove the XHTTP inbound from `/etc/ward/base.json` and re-render.
- To change a server's ways: edit `/etc/ward/base.json`, then
  `WARD_HOME=/etc/ward ward-agent render` (restarts Xray, about a second).
- Still to do: Reality pointed at our own site instead of ya.ru (needs a
  domain whose A record points at the entry), both countries on 443.
