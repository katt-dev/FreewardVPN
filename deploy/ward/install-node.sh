#!/usr/bin/env bash
# Prepares a Ward Server next to a running 3x-ui, without touching it:
# Xray, the agent, /etc/ward built from 3x-ui's own settings and keys, the
# systemd units, and the bot's SSH key locked to the agent. Nothing switches
# here; switch-node.sh does that, and rollback-node.sh undoes it.
#
# Run on the server as root:  bash install-node.sh "<bot public key>"
set -euo pipefail
BOT_KEY=${1:?the bot public key}
HERE=$(cd "$(dirname "$0")" && pwd)
XUI=/usr/local/x-ui/bin

# Xray and its site lists, the same build 3x-ui runs now.
install -m 755 "$XUI/xray-linux-amd64" /usr/local/bin/xray
for f in "$XUI"/*.dat; do
  install -m 644 "$f" "/usr/local/bin/$(basename "$f")"
done
install -m 700 "$HERE/ward-agent.py" /usr/local/sbin/ward-agent
install -d -m 700 /etc/ward

# base.json and users.json from 3x-ui's running configuration and database.
python3 - <<'PY'
import json, os, sqlite3, subprocess
c = json.load(open("/usr/local/x-ui/bin/config.json"))

# 3x-ui keeps its data in SQLite or, in newer builds, PostgreSQL
# (XUI_DB_TYPE / XUI_DB_DSN in /etc/default/x-ui).
env = {}
try:
    for line in open("/etc/default/x-ui"):
        if "=" in line:
            k, v = line.strip().split("=", 1)
            env[k] = v.strip('"')
except FileNotFoundError:
    pass
def rows(query):
    if env.get("XUI_DB_TYPE") == "postgres":
        sql = "select coalesce(json_agg(t), '[]') from (%s) t" % query
        out = subprocess.run(["psql", env["XUI_DB_DSN"], "-At", "-c", sql],
                             capture_output=True, text=True, check=True).stdout
        return json.loads(out)
    db = sqlite3.connect("file:/etc/x-ui/x-ui.db?mode=ro", uri=True)
    cur = db.execute(query)
    names = [d[0] for d in cur.description]
    return [dict(zip(names, r)) for r in cur]

expiry = {}
try:
    for r in rows("select email, expiry_time, enable, up, down from client_traffics"):
        expiry[r["email"]] = r
except Exception as e:
    print("no expiry dates from 3x-ui:", e)
# The keys come from the panel's database: its config.json is only rewritten
# when Xray restarts, so it can miss keys added since.
live = {}
try:
    for r in rows("select tag, settings from inbounds"):
        live[r["tag"]] = json.loads(r["settings"]).get("clients", [])
except Exception as e:
    print("keys from config.json only:", e)
if not any(live.values()):
    print("the database has no keys; using config.json")
    live = {}
users = {}
inbounds = []
for ib in c["inbounds"]:
    if ib.get("protocol") != "vless":
        continue
    ib = json.loads(json.dumps(ib))
    for cl in live.get(ib.get("tag"), ib["settings"].get("clients", [])):
        t = expiry.get(cl["email"], {})
        exp = int(t.get("expiry_time") or cl.get("expiryTime") or 0)
        enable = bool(t.get("enable", True)) and cl.get("enable", True)
        u = users.setdefault(cl["email"], {"id": cl["id"], "flow": cl.get("flow", ""), "expiry_ms": exp,
                                           "enable": enable, "up": int(t.get("up") or 0),
                                           "down": int(t.get("down") or 0), "inbounds": []})
        u["enable"] = u["enable"] and enable
        u["inbounds"].append(ib["tag"])
    ib["settings"]["clients"] = []
    inbounds.append(ib)
# A key on every port needs no list: new ports will reach it too.
for u in users.values():
    if len(u["inbounds"]) == len(inbounds):
        del u["inbounds"]
api = {"tag": "api", "listen": "127.0.0.1", "port": 10085, "protocol": "dokodemo-door",
       "settings": {"address": "127.0.0.1"}}
base = {
    "log": {"loglevel": "warning", "access": "none"},
    "api": {"tag": "api", "services": ["HandlerService", "LoggerService", "StatsService", "RoutingService"]},
    "stats": {},
    "policy": c.get("policy", {}),
    "inbounds": [api] + inbounds,
    "outbounds": [o for o in c["outbounds"] if o.get("tag") != "api"],
    "routing": c.get("routing", {}),
}
if os.path.exists("/etc/ward/users.json"):
    print("users.json exists, kept as it is")
else:
    json.dump(users, open("/etc/ward/users.json", "w"), indent=1, sort_keys=True)
json.dump(base, open("/etc/ward/base.json", "w"), indent=1, sort_keys=True)
os.chmod("/etc/ward/base.json", 0o600)
os.chmod("/etc/ward/users.json", 0o600)
print("keys:", len(users), "inbounds:", [i["tag"] for i in inbounds],
      "on some ports only:", sorted(e for e, u in users.items() if "inbounds" in u))
PY
# config.json without restarting anything yet.
WARD_HOME=/etc/ward /usr/local/sbin/ward-agent write
/usr/local/bin/xray run -test -c /etc/ward/config.json

cat >/etc/systemd/system/ward-xray.service <<'UNIT'
[Unit]
Description=Ward Server (Xray)
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=/usr/local/bin/xray run -c /etc/ward/config.json
Restart=always
RestartSec=2
LimitNOFILE=1048576

[Install]
WantedBy=multi-user.target
UNIT
cat >/etc/systemd/system/ward-sweep.service <<'UNIT'
[Unit]
Description=Ward Server: expire keys, save traffic

[Service]
Type=oneshot
ExecStart=/usr/local/sbin/ward-agent sweep
UNIT
cat >/etc/systemd/system/ward-sweep.timer <<'UNIT'
[Unit]
Description=Ward Server sweep every minute

[Timer]
OnBootSec=1min
OnUnitActiveSec=1min

[Install]
WantedBy=timers.target
UNIT
systemctl daemon-reload

# The bot's key may run the agent and nothing else.
mkdir -p /root/.ssh && chmod 700 /root/.ssh && touch /root/.ssh/authorized_keys
LINE="command=\"/usr/local/sbin/ward-agent\",restrict $BOT_KEY"
grep -qxF "$LINE" /root/.ssh/authorized_keys || echo "$LINE" >> /root/.ssh/authorized_keys
chmod 600 /root/.ssh/authorized_keys
echo "Ward Server is ready next to 3x-ui. Nothing was switched."
