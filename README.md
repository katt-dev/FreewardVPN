<div align="center">
  <img src="brand/avatar-light.png" alt="Freeward VPN logo" width="96" height="96">
  <h1>Freeward VPN</h1>
  <p>A VPN you can set up from Telegram in a few taps.</p>
  <p><a href="https://t.me/FreewardVPN_Bot">Get connected</a> · <a href="https://freeward.space/">Website</a> · <a href="https://t.me/FreewardVPN_Manager">Support</a></p>
</div>

## What you get

- **Auto selection** measures live routes and picks the lowest available latency in compatible clients.
- **Redundant routing** gives each published location two entry paths through Moscow. Russian services use local routing on those entries.
- **Ad-domain filtering** blocks common advertising and tracker hosts on supported routes.
- **Telegram setup** with device keys, subscriptions, gifts, referrals and manual pause and resume.
- **Russian and English** for the bot, Mini App and compatible subscription profiles.

## Project layout

| Directory | Contents |
| --- | --- |
| [`internal/bot`](internal/bot) | Go service, Telegram bot, payments and subscription API |
| [`internal/bot/webapp`](internal/bot/webapp) | Mini App and public website |
| [`app`](app) | Flutter client source |
| [`deploy`](deploy) | Deployment templates, Ward agent and website export |
| [`brand`](brand) | Logo and brand assets |

## Development

Use the Go version in [`internal/bot/go.mod`](internal/bot/go.mod).

```sh
cd internal/bot
go test ./...
```

Set the values described in [`deploy/freeward.env.example`](deploy/freeward.env.example) to run the bot with `go run .`. The configuration templates use placeholder values. Keep credentials and client data on the deployment host.

Run `python3 deploy/export_public_site.py` from the repository root to build the static website. The output is written to `.work/public-site`.

See [security and vulnerability reporting](SECURITY.md).
