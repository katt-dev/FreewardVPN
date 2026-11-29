#!/usr/bin/env python3
"""Ward agent: the only thing on a Ward Server that the bot may call.

The bot logs in with its own SSH key, which is locked to this script
(command= in authorized_keys), so the key can do these few things and
nothing else:

  add <email> <uuid> <flow> <expiry_ms>   give a key (or replace it)
  update <email> <uuid> <expiry_ms>        change its expiry date
  del <email>                              take a key away
  has <email>                              yes / no
  list                                     every key with its traffic (JSON)
  online                                   names connected right now (JSON)
  lastonline                               name -> last seen, ms (JSON)
  status                                   running / stopped
  sweep                                    expire keys, save traffic (cron)
  write                                    write config.json only
  render                                   write config.json, restart Xray

Keys live in users.json, the rest of Xray's configuration in base.json.
Xray runs from config.json, which is base.json plus the keys. Everyday
changes go through Xray's API while it runs, so nobody is disconnected;
the files are kept in step, so a restart brings back the same state.
Expired keys are taken away here (every minute), as the panel used to,
so this works even while the bot is down.
"""
import base64
import copy
import ipaddress
import json
import os
import re
import socket
import subprocess
import sys
import time
import tempfile

try:
    import fcntl  # one change at a time (absent on Windows, where it is tested)
except ImportError:
    fcntl = None

HOME = os.environ.get("WARD_HOME", "/etc/ward")
XRAY = os.environ.get("WARD_XRAY", "/usr/local/bin/xray")
API = os.environ.get("WARD_API", "127.0.0.1:10085")
UNIT = os.environ.get("WARD_UNIT", "ward-xray")
BASE = os.path.join(HOME, "base.json")
USERS = os.path.join(HOME, "users.json")
CONFIG = os.path.join(HOME, "config.json")

EMAIL = re.compile(r"^[A-Za-z0-9_.@-]{1,64}$")
UUID = re.compile(r"^[0-9a-fA-F-]{36}$")
FLOW = re.compile(r"^[a-z-]{0,32}$")


def now_ms():
    return int(time.time() * 1000)


def load(path, empty):
    try:
        with open(path) as f:
            return json.load(f)
    except FileNotFoundError:
        return empty


def save(path, data):
    tmp = path + ".tmp"
    with open(tmp, "w") as f:
        json.dump(data, f, indent=1, sort_keys=True)
    os.replace(tmp, path)


def user_inbounds(base, user=None):
    """The inbounds that carry people's keys (VLESS). A key with an
    "inbounds" list (tags) is only on those; without one it is on all."""
    found = [i for i in base.get("inbounds", []) if i.get("protocol") == "vless" and i.get("tag")]
    if user is not None and user.get("inbounds") is not None:
        found = [i for i in found if i["tag"] in user["inbounds"]]
    return found


def active(user):
    return user.get("enable", True) and (user.get("expiry_ms", 0) == 0 or user["expiry_ms"] > now_ms())


def client(email, user, inbound):
    c = {"id": user["id"], "email": email, "level": 0}
    # Vision works on plain TCP only; on XHTTP the client sends no flow and
    # a key that asks for one would be turned away.
    network = (inbound.get("streamSettings") or {}).get("network", "tcp")
    if user.get("flow") and network in ("tcp", "raw"):
        c["flow"] = user["flow"]
    return c


def api(verb, *args):
    # Flags go before the other arguments: Xray stops reading flags there.
    return subprocess.run([XRAY, "api", verb, "--server=" + API, *args],
                          capture_output=True, text=True, timeout=15)


def api_add(base, email, user):
    for inbound in user_inbounds(base, user):
        # Xray checks the piece as an inbound, so it needs the port too.
        piece = {"inbounds": [{"tag": inbound["tag"], "protocol": "vless",
                               "port": inbound.get("port"), "listen": inbound.get("listen", "0.0.0.0"),
                               "settings": {"clients": [client(email, user, inbound)], "decryption": "none"}}]}
        path = os.path.join(HOME, ".adu.json")
        with open(path, "w") as f:
            json.dump(piece, f)
        api("adu", path)
        os.remove(path)


def api_remove(base, email, user):
    for inbound in user_inbounds(base, user):
        api("rmu", "-tag=" + inbound["tag"], email)


def rendered(base, users):
    config = json.loads(json.dumps(base))
    for inbound in user_inbounds(config):
        settings = inbound.setdefault("settings", {})
        settings["clients"] = [client(e, u, inbound) for e, u in sorted(users.items())
                               if active(u) and inbound in user_inbounds(config, u)]
        settings.setdefault("decryption", "none")
    return config


def render(base, users):
    save(CONFIG, rendered(base, users))


def checked_xray(arguments, config):
    with tempfile.NamedTemporaryFile(mode="w", dir=HOME, suffix=".json") as source:
        json.dump(config, source)
        source.flush()
        result = subprocess.run([XRAY, *arguments, source.name], capture_output=True, text=True, timeout=12)
    if result.returncode:
        raise RuntimeError("Xray rejected " + " ".join(arguments[:2]))
    return result.stdout


def exit_answers(outbound, relay=None):
    with socket.socket() as listener:
        listener.bind(("127.0.0.1", 0))
        port = listener.getsockname()[1]
    settings = {"log": {"loglevel": "none"}, "outbounds": [outbound],
                "inbounds": [{"listen": "127.0.0.1", "port": port, "protocol": "socks"}]}
    if relay is not None:
        settings["outbounds"].append(relay)
    with tempfile.NamedTemporaryFile(mode="w", dir=HOME, suffix=".json") as source:
        json.dump(settings, source)
        source.flush()
        with subprocess.Popen([XRAY, "run", "-config", source.name], stdout=subprocess.DEVNULL,
                              stderr=subprocess.DEVNULL) as proc:
            try:
                for _ in range(15):
                    try:
                        with socket.create_connection(("127.0.0.1", port), timeout=0.15):
                            break
                    except OSError:
                        if proc.poll() is not None:
                            return False
                        time.sleep(0.06)
                for _ in range(2):
                    response = subprocess.run(["curl", "-sI", "--max-time", "4", "--socks5-hostname", f"127.0.0.1:{port}",
                                               "-o", "/dev/null", "-w", "%{http_code}",
                                               "https://cp.cloudflare.com/generate_204"], capture_output=True, text=True, timeout=5)
                    if response.stdout != "204":
                        return False
                return True
            finally:
                if proc.poll() is None:
                    proc.terminate()


def add_exit(base, users, request):
    port = request["listen_port"]
    host = str(ipaddress.ip_address(request["host"]))
    remote_port = request["port"]
    if not (8445 <= port <= 8499 and 1 <= remote_port <= 65535 and
            UUID.fullmatch(request["id"]) and re.fullmatch(r"[\w-]{43}", request["public_key"], re.ASCII) and
            re.fullmatch(r"[A-Za-z0-9.-]{1,253}", request["server_name"]) and
            re.fullmatch(r"[0-9a-fA-F]{0,16}", request["short_id"]) and request["flow"] in ("", "xtls-rprx-vision")):
        raise ValueError("invalid exit settings")

    tag = f"in-{port}-tcp"
    exit_tag = f"exit-{port}"
    outbound = {"tag": exit_tag, "protocol": "vless", "settings": {"vnext": [{
        "address": host, "port": remote_port, "users": [{"id": request["id"], "encryption": "none", "flow": request["flow"]}],
    }]}, "streamSettings": {"network": "tcp", "security": "reality", "realitySettings": {
        "serverName": request["server_name"], "publicKey": request["public_key"],
        "shortId": request["short_id"], "fingerprint": "firefox", "spiderX": "/",
    }}}
    existing = next((o for o in base["outbounds"] if o["tag"] == exit_tag), None)
    requested_relay = request.get("relay_tag")
    if requested_relay not in (None, "n1", "exit-8443", "exit-8444"):
        raise ValueError("invalid reserve route")
    relay_tag = requested_relay or (existing or {}).get("streamSettings", {}).get("sockopt", {}).get("dialerProxy") or "n1"
    relay = next((o for o in base["outbounds"] if o["tag"] == relay_tag and o["protocol"] == "vless"), None)
    if existing is not None:
        identity = copy.deepcopy(existing)
        identity["streamSettings"].pop("sockopt", None)
        if identity != outbound or not any(i["tag"] == tag and i.get("port") == port for i in base["inbounds"]):
            raise ValueError("exit port already belongs to another route")
        existing_relay = existing["streamSettings"].get("sockopt", {}).get("dialerProxy")
        if (requested_relay is None or existing_relay == requested_relay) and exit_answers(existing, relay):
            print("ok")
            return
    if requested_relay is not None or not exit_answers(outbound):
        if relay is None:
            raise RuntimeError("exit unavailable and no reserve relay is configured")
        outbound["streamSettings"]["sockopt"] = {"dialerProxy": relay["tag"]}
        if not exit_answers(outbound, relay):
            raise RuntimeError("exit unavailable both directly and through the reserve relay")

    if existing is not None:
        candidate = copy.deepcopy(base)
        candidate["outbounds"][base["outbounds"].index(existing)] = outbound
        config = rendered(candidate, users)
        checked_xray(["run", "-test", "-config"], config)
        try:
            api("rmo", exit_tag).check_returncode()
            checked_xray(["api", "ado", "--server=" + API], {"outbounds": [outbound]})
            save(BASE, candidate)
            save(CONFIG, config)
        except Exception:
            api("rmo", exit_tag)
            checked_xray(["api", "ado", "--server=" + API], {"outbounds": [existing]})
            save(BASE, base)
            render(base, users)
            raise
        print("ok")
        return
    if any(i.get("port") == port or i["tag"] == tag for i in base["inbounds"]):
        raise ValueError("entry port is occupied")

    main = next(i for i in user_inbounds(base) if i.get("port") == 443 and
                i.get("streamSettings", {}).get("network") in ("tcp", "raw"))
    updated_users = copy.deepcopy(users)
    for user in updated_users.values():
        if main["tag"] in (user.get("inbounds") or []):
            user["inbounds"].append(tag)

    candidate = copy.deepcopy(base)
    inbound = copy.deepcopy(main)
    inbound.update(tag=tag, port=port)
    candidate["inbounds"].append(inbound)
    candidate["outbounds"].append(outbound)
    routing = candidate["routing"]
    rules = routing["rules"]
    for rule in rules:
        if rule.get("ruleTag") == "freeward-ad-domains" and rule.get("inboundTag"):
            rule["inboundTag"].append(tag)
    at = next(i for i, rule in enumerate(rules) if "geosite:youtube" in rule.get("domain", []))
    route = {"type": "field", "inboundTag": [tag], "outboundTag": exit_tag}
    rules.insert(at, dict(route, domain=["geosite:youtube", "geosite:google"], ruleTag=f"ward-google-{port}"))
    rules.append(dict(route, ruleTag=f"ward-exit-{port}"))
    config = rendered(candidate, updated_users)
    checked_xray(["run", "-test", "-config"], config)

    applied = []
    try:
        for command, fragment in [("ado", {"outbounds": [outbound]}), ("adrules", {"routing": routing}),
                                  ("adi", {"inbounds": [config["inbounds"][-1]]})]:
            applied.append(command)
            checked_xray(["api", command, "--server=" + API], fragment)
        with socket.create_connection(("127.0.0.1", port), timeout=3):
            pass
        save(BASE, candidate)
        save(USERS, updated_users)
        save(CONFIG, config)
    except Exception:
        if "adi" in applied:
            api("rmi", tag)
        if "adrules" in applied:
            checked_xray(["api", "adrules", "--server=" + API], {"routing": base["routing"]})
        if "ado" in applied:
            api("rmo", exit_tag)
        save(BASE, base)
        save(USERS, users)
        render(base, users)
        raise
    print("ok")


def stats(reset):
    """Traffic per name since the last reset: {name: [up, down]}."""
    out = api("statsquery", "-pattern", "user>>>", *(["-reset"] if reset else []))
    got = {}
    try:
        for item in json.loads(out.stdout or "{}").get("stat", []):
            parts = item.get("name", "").split(">>>")
            if len(parts) == 4 and parts[2] == "traffic":
                pair = got.setdefault(parts[1], [0, 0])
                pair[0 if parts[3] == "uplink" else 1] += int(item.get("value", 0))
    except ValueError:
        pass
    return got


def online():
    out = api("statsgetallonlineusers")
    try:
        names = json.loads(out.stdout or "{}").get("users", [])
    except ValueError:
        return []
    # Xray reports "user>>>name>>>online"; keep just the names.
    return sorted({n.split(">>>")[1] if ">>>" in n else n for n in names})


def main(argv):
    if not argv:
        print("usage: see the top of this file", file=sys.stderr)
        return 2
    os.makedirs(HOME, exist_ok=True)
    with open(os.path.join(HOME, ".lock"), "w") as lock:
        if fcntl:
            fcntl.flock(lock, fcntl.LOCK_EX)
        return run(argv)


def run(argv):
    verb, args = argv[0], argv[1:]
    base = load(BASE, {})
    users = load(USERS, {})

    if verb == "add" and len(args) == 4:
        email, uid, flow, expiry = args
        if not (EMAIL.match(email) and UUID.match(uid) and FLOW.match(flow) and expiry.isdigit()):
            return bad()
        if flow == "none":
            flow = ""  # the bot cannot send an empty word
        old = users.get(email)
        if old and active(old):
            api_remove(base, email, old)
        users[email] = {**(old or {}), "id": uid, "flow": flow, "expiry_ms": int(expiry), "enable": True}
        save(USERS, users)
        if active(users[email]):
            api_add(base, email, users[email])
        render(base, users)
        print("ok")
    elif verb == "update" and len(args) == 3:
        email, uid, expiry = args
        if email not in users or not (UUID.match(uid) and expiry.isdigit()):
            return bad()
        was = active(users[email])
        users[email].update({"id": uid, "expiry_ms": int(expiry), "enable": True})
        save(USERS, users)
        if was:
            api_remove(base, email, users[email])
        if active(users[email]):
            api_add(base, email, users[email])
        render(base, users)
        print("ok")
    elif verb == "del" and len(args) == 1:
        email = args[0]
        if email in users:
            api_remove(base, email, users[email])
            del users[email]
            save(USERS, users)
            render(base, users)
        print("ok")
    elif verb == "has" and len(args) == 1:
        print("yes" if args[0] in users else "no")
    elif verb == "list":
        print(json.dumps([{"email": e, "uuid": u["id"], "expiryTime": u.get("expiry_ms", 0),
                           "enable": active(u), "inboundIds": [],
                           "traffic": {"up": u.get("up", 0), "down": u.get("down", 0)}}
                          for e, u in sorted(users.items())]))
    elif verb == "online":
        print(json.dumps(online()))
    elif verb == "lastonline":
        print(json.dumps({e: u["last_online"] for e, u in users.items() if u.get("last_online")}))
    elif verb == "status":
        state = subprocess.run(["systemctl", "is-active", UNIT], capture_output=True, text=True).stdout.strip()
        print("running" if state == "active" else "stopped")
    elif verb == "addexit" and len(args) == 1:
        try:
            add_exit(base, users, json.loads(base64.urlsafe_b64decode(args[0])))
        except (ValueError, KeyError, TypeError, RuntimeError, OSError, subprocess.SubprocessError) as error:
            print(str(error) if type(error) is RuntimeError else type(error).__name__, file=sys.stderr)
            return 1
    elif verb == "sweep":
        changed = False
        for email, user in users.items():
            if user.get("enable", True) and not active(user):
                api_remove(base, email, user)
                user["enable"] = False
                changed = True
        for email, (up, down) in stats(reset=True).items():
            if email in users and (up or down):
                users[email]["up"] = users[email].get("up", 0) + up
                users[email]["down"] = users[email].get("down", 0) + down
                changed = True
        for email in online():
            if email in users:
                users[email]["last_online"] = now_ms()
                changed = True
        if changed:
            save(USERS, users)
            render(base, users)
        print("ok")
    elif verb == "write":
        render(base, users)  # config.json only; Xray keeps running as it is
        print("ok")
    elif verb == "render":
        render(base, users)
        subprocess.run(["systemctl", "restart", UNIT], check=False)
        print("ok")
    else:
        return bad()
    return 0


def bad():
    print("refused", file=sys.stderr)
    return 2


if __name__ == "__main__":
    # Called through SSH with a forced command: the request is in
    # SSH_ORIGINAL_COMMAND, split on spaces (no shell is ever involved).
    request = os.environ.get("SSH_ORIGINAL_COMMAND")
    sys.exit(main(request.split() if request else sys.argv[1:]))
