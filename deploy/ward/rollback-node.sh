#!/usr/bin/env bash
# Brings 3x-ui back on a server that was switched to Ward Server.
set -euo pipefail
systemctl disable --now ward-sweep.timer ward-xray >/dev/null 2>&1 || true
systemctl enable --now x-ui
sleep 2
systemctl is-active x-ui
