#!/usr/bin/env python3
"""Validate, enable or disable the Ward ad-domain rule without restarting Xray."""

import argparse
import copy
import fcntl
import json
import os
from pathlib import Path
import subprocess
import tempfile


RULE_TAG = "freeward-ad-domains"
DOMAINS = [
    "geosite:category-ads",
    "full:ads.pubmatic.com",
    "full:fastlane.rubiconproject.com",
    "full:htlb.casalemedia.com",
    "full:track.adform.net",
]
XRAY = "/usr/local/bin/xray"
API = "127.0.0.1:10085"
HOME = Path("/etc/ward")


def xray(*args, data=None):
    result = subprocess.run(
        [XRAY, *args], input=None if data is None else json.dumps(data),
        capture_output=True, text=True, timeout=15,
    )
    if result.returncode:
        raise RuntimeError("Xray rejected " + " ".join(args[:2]))
    return result.stdout


def set_rules(routing):
    xray("api", "adrules", "--server=" + API, "stdin:", data={"routing": routing})


def running_rules():
    response = json.loads(xray("api", "lsrules", "--server=" + API))
    return [(entry["tag"], entry.get("ruleTag", "")) for entry in response.get("rules", [])]


def rule_signature(routing):
    return [(r.get("outboundTag", "") or r.get("balancerTag", ""), r.get("ruleTag", ""))
            for r in routing["rules"]]


def write_config(path, data):
    metadata = path.stat()
    fd, temp = tempfile.mkstemp(prefix=".ad-filter-", dir=HOME)
    try:
        with os.fdopen(fd, "w") as file:
            os.fchown(file.fileno(), metadata.st_uid, metadata.st_gid)
            os.fchmod(file.fileno(), metadata.st_mode & 0o777)
            json.dump(data, file, indent=1)
            file.write("\n")
        os.replace(temp, path)
    finally:
        if os.path.exists(temp):
            os.unlink(temp)


def update(action):
    base_path, config_path = HOME / "base.json", HOME / "config.json"
    base = json.loads(base_path.read_text())
    config = json.loads(config_path.read_text())
    original = base["routing"]
    if config["routing"] != original or running_rules() != rule_signature(original):
        raise RuntimeError("saved routing differs from running routing")

    blocked = next((o["tag"] for o in base["outbounds"] if o["protocol"] == "blackhole"), None)
    inbound_tags = [i["tag"] for i in base["inbounds"] if i["protocol"] == "vless"]
    if not blocked or not inbound_tags:
        raise RuntimeError("expected Ward VLESS and blackhole outbounds")
    changed = copy.deepcopy(original)
    rules = [r for r in original["rules"] if r.get("ruleTag") != RULE_TAG]
    if action != "disable":
        # Preserve the API and local abuse protection ahead of the domain filter.
        insertion = next((i for i, r in enumerate(rules) if r.get("outboundTag") not in ("api", blocked)), len(rules))
        rules.insert(insertion, {"type": "field", "ruleTag": RULE_TAG, "inboundTag": inbound_tags,
                                 "domain": DOMAINS, "outboundTag": blocked})
    changed["rules"] = rules
    candidate = dict(config, routing=changed)
    xray("run", "-test", "-config", "stdin:", data=candidate)
    if action == "check":
        print("candidate valid; no changes applied")
        return
    if changed == original:
        print("already " + ("disabled" if action == "disable" else "enabled"))
        return

    try:
        set_rules(changed)
        if running_rules() != rule_signature(changed):
            raise RuntimeError("Xray did not load the expected rules")
        write_config(base_path, dict(base, routing=changed))
        write_config(config_path, candidate)
    except Exception:
        set_rules(original)
        write_config(base_path, base)
        write_config(config_path, config)
        raise
    print("disabled" if action == "disable" else "enabled and saved")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=("check", "enable", "disable"))
    args = parser.parse_args()
    with (HOME / ".lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX)
        update(args.action)
