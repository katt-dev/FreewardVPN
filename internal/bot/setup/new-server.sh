#!/usr/bin/env bash
# Turns a freshly rented Ubuntu server into a Freeward server. The bot's owner
# gets a one line command under "My servers": it runs this script with the
# answers filled in, and the server then reports to the bot by itself.
#
# Run by hand it prints a line to send to the bot with /addserver:
#
#   ssh root@SERVER_IP 'bash -s' -- "🇩🇪 Germany" L < new-server.sh
#
# Arguments: display name, lowest plan letter that sees it (L C W T), and
# optionally the TLS 1.3 site to use as the disguise.
set -euo pipefail

NAME=${FREEWARD_NAME:-${1:?server name}}
MIN_TIER=${FREEWARD_TIER:-${2:-L}}
TARGET=${3:-}

XUI=/usr/local/x-ui/x-ui
XRAY=/usr/local/x-ui/bin/xray-linux-amd64

apt-get update -qq
apt-get install -y -qq curl jq openssl >/dev/null
sysctl -qw net.core.default_qdisc=fq net.ipv4.tcp_congestion_control=bbr

bash <(curl -Ls https://raw.githubusercontent.com/MHSanaei/3x-ui/master/install.sh) </dev/null >/dev/null 2>&1 || true

# The disguise must be a real TLS 1.3 site that answers quickly from here.
if [ -z "$TARGET" ]; then
  best=9
  for site in www.microsoft.com www.apple.com www.amazon.com dl.google.com; do
    if took=$(curl -so /dev/null --tlsv1.3 --http2 -m 5 -w '%{time_connect}' "https://$site/"); then
      if awk "BEGIN{exit !($took < $best)}"; then
        best=$took
        TARGET=$site
      fi
    fi
  done
  if [ -z "$TARGET" ]; then
    echo "No disguise site answered from this server." >&2
    exit 1
  fi
fi

ADDRESS=$(curl -4 -s https://api.ipify.org)
PORT=$((20000 + RANDOM % 30000))
USER_NAME=$(openssl rand -hex 8)
PASSWORD=$(openssl rand -hex 16)
BASE_PATH=$(openssl rand -hex 10)

# The panel gets its own certificate. The bot pins its fingerprint, so it needs
# no domain and can never be fooled by a look-alike.
mkdir -p /etc/x-ui/cert
openssl req -x509 -newkey rsa:2048 -nodes -days 3650 -subj "/CN=freeward" \
  -keyout /etc/x-ui/cert/panel.key -out /etc/x-ui/cert/panel.crt 2>/dev/null
chmod 600 /etc/x-ui/cert/panel.key
FINGERPRINT=$(openssl x509 -in /etc/x-ui/cert/panel.crt -noout -fingerprint -sha256 | cut -d= -f2)

"$XUI" setting -username "$USER_NAME" -password "$PASSWORD" -port "$PORT" -webBasePath "/$BASE_PATH" >/dev/null
"$XUI" cert -webCert /etc/x-ui/cert/panel.crt -webCertKey /etc/x-ui/cert/panel.key >/dev/null
systemctl restart x-ui
sleep 5

PANEL="https://127.0.0.1:$PORT/$BASE_PATH"
COOKIES=$(mktemp)
trap 'rm -f "$COOKIES"' EXIT
page_token() {
  curl -sk -b "$COOKIES" -c "$COOKIES" "$1" | sed -n 's/.*name="csrf-token" content="\([^"]*\)".*/\1/p'
}
CSRF=$(page_token "$PANEL/")
curl -sk -b "$COOKIES" -c "$COOKIES" -H "X-CSRF-Token: $CSRF" -H 'Content-Type: application/json' \
  -d "$(jq -n --arg u "$USER_NAME" --arg p "$PASSWORD" '{username:$u,password:$p}')" "$PANEL/login" >/dev/null
CSRF=$(page_token "$PANEL/panel/")

KEYS=$("$XRAY" x25519)
PRIVATE=$(echo "$KEYS" | awk 'NR==1{print $NF}')
PUBLIC=$(echo "$KEYS" | awk 'NR==2{print $NF}')
SHORT_ID=$(openssl rand -hex 8)

STREAM=$(jq -nc --arg target "$TARGET" --arg private "$PRIVATE" --arg public "$PUBLIC" --arg sid "$SHORT_ID" '{
  network: "tcp", tcpSettings: {header: {type: "none"}}, security: "reality",
  realitySettings: {show: false, xver: 0, target: ($target + ":443"), serverNames: [$target],
    privateKey: $private, shortIds: [$sid],
    settings: {publicKey: $public, fingerprint: "firefox", serverName: "", spiderX: "/"}}}')
SNIFF='{"enabled":true,"destOverride":["http","tls","quic"],"routeOnly":true,"metadataOnly":false}'
SETTINGS='{"clients":[],"decryption":"none","fallbacks":[]}'

# A repeated run replaces what an earlier, interrupted run left behind.
for OLD in $(curl -sk -b "$COOKIES" -H "X-CSRF-Token: $CSRF" "$PANEL/panel/api/inbounds/list" | jq -r '.obj[]? | select(.port == 443) | .id'); do
  curl -sk -b "$COOKIES" -H "X-CSRF-Token: $CSRF" -X POST "$PANEL/panel/api/inbounds/del/$OLD" >/dev/null
done

ANSWER=$(curl -sk -b "$COOKIES" -H "X-CSRF-Token: $CSRF" "$PANEL/panel/api/inbounds/add" \
  --data-urlencode "remark=$NAME" -d enable=true -d port=443 -d protocol=vless -d tag=in-443-tcp \
  -d expiryTime=0 -d total=0 -d listen= --data-urlencode "settings=$SETTINGS" \
  --data-urlencode "streamSettings=$STREAM" --data-urlencode "sniffing=$SNIFF")
INBOUND=$(echo "$ANSWER" | jq -r '.obj.id // empty')
if [ -z "$INBOUND" ]; then
  echo "The panel refused the inbound: $(echo "$ANSWER" | jq -r .msg)" >&2
  exit 1
fi

# Install the same ad-domain rule as on the Ward entries before accepting clients.
panel_xray() {
  local endpoint=$1
  shift
  curl -fskS -b "$COOKIES" -H "X-CSRF-Token: $CSRF" -H 'X-Requested-With: XMLHttpRequest' \
    -X POST "$PANEL/panel/api/$endpoint" "$@"
}

INBOUND_TAG=$(curl -fskS -b "$COOKIES" -H "X-CSRF-Token: $CSRF" \
  "$PANEL/panel/api/inbounds/get/$INBOUND" | jq -er '.obj.tag | select(type == "string" and length > 0)')
XRAY_SETTINGS=$(panel_xray xray/ | jq -ec '.obj | if type == "string" then fromjson else . end')
FILTERED=$(jq -ec --arg inbound "$INBOUND_TAG" '
  .xraySetting | if type == "string" then fromjson else . end
  | ([.outbounds[] | select(.protocol == "blackhole") | .tag] | first) as $blocked
  | if $blocked == null then error("Xray blackhole outbound is missing") else . end
  | .routing.rules = ([{
      type: "field", ruleTag: "freeward-ad-domains", inboundTag: [$inbound],
      domain: ["geosite:category-ads", "full:ads.pubmatic.com", "full:fastlane.rubiconproject.com",
        "full:htlb.casalemedia.com", "full:track.adform.net"], outboundTag: $blocked
    }] + [.routing.rules[] | select(.ruleTag != "freeward-ad-domains")])' <<< "$XRAY_SETTINGS")
printf '%s\n' "$FILTERED" | XRAY_LOCATION_ASSET="$(dirname "$XRAY")" "$XRAY" run -test -config stdin: >/dev/null
TEST_URL=$(jq -r '.outboundTestUrl // ""' <<< "$XRAY_SETTINGS")
panel_xray xray/update --data-urlencode "xraySetting=$FILTERED" \
  --data-urlencode "outboundTestUrl=$TEST_URL" | jq -e '.success == true' >/dev/null
panel_xray server/restartXrayService | jq -e '.success == true' >/dev/null

if command -v ufw >/dev/null && ufw status | grep -q active; then
  ufw allow 443 >/dev/null
  ufw allow "$PORT" >/dev/null
fi

TEMPLATE="vless://{UUID}@$ADDRESS:443?type=tcp&security=reality&encryption=none&flow=xtls-rprx-vision"
TEMPLATE="$TEMPLATE&pbk=$PUBLIC&fp=firefox&sni=$TARGET&sid=$SHORT_ID&spx=%2F#$(jq -rn --arg n "$NAME" '$n|@uri')"

CONFIG=$(jq -nc --arg name "$NAME" --arg url "https://$ADDRESS:$PORT/$BASE_PATH" --arg user "$USER_NAME" \
  --arg pass "$PASSWORD" --argjson inbound "$INBOUND" --arg tier "$MIN_TIER" --arg link "$TEMPLATE" --arg pin "$FINGERPRINT" \
  '{name:$name,url:$url,user:$user,pass:$pass,inbounds:[$inbound],min_tier:$tier,link_template:$link,
    flow:"xtls-rprx-vision",cert_sha256:$pin}')

echo
if [ -n "${FREEWARD_REPORT:-}" ]; then
  curl -fsS -m 90 -H 'Content-Type: application/json' -d "$CONFIG" "$FREEWARD_REPORT" >/dev/null
  echo "Done. The bot will message you when this server is ready."
else
  echo "Done. Send this line to the bot from the owner account:"
  echo
  echo "/addserver $(echo "$CONFIG" | base64 -w0)"
fi
