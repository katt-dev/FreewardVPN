#!/usr/bin/env bash
# Moves a server from 3x-ui to Ward Server: Xray from 3x-ui stops and Ward's
# Xray takes the same ports with the same keys (about a second of reconnect).
# 3x-ui is only stopped, so rollback-node.sh can bring it back at once.
set -euo pipefail
/usr/local/bin/xray run -test -c /etc/ward/config.json >/dev/null
systemctl stop x-ui
systemctl disable x-ui >/dev/null 2>&1 || true
systemctl enable --now ward-xray >/dev/null 2>&1
systemctl enable --now ward-sweep.timer >/dev/null 2>&1
sleep 2
if ! systemctl is-active --quiet ward-xray; then
  echo "Ward's Xray did not start; bringing 3x-ui back" >&2
  systemctl disable --now ward-xray ward-sweep.timer >/dev/null 2>&1 || true
  systemctl enable --now x-ui
  exit 1
fi
echo "Switched to Ward Server. Open ports now:"
ss -ltn | awk 'NR>1 {print $4}' | grep -vE '^127\.|^\[::1\]' | sort -u
