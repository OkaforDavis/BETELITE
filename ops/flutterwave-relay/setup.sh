#!/usr/bin/env bash
# CrestArena Flutterwave relay: a tiny proxy with ONE fixed address, so
# Flutterwave's IP whitelist only ever needs that address (Render's own
# outbound addresses keep changing).
#
# Run on a fresh Ubuntu server (e.g. Oracle Cloud "Always Free"):
#   curl -fsSL https://raw.githubusercontent.com/OkaforDavis/BETELITE/main/ops/flutterwave-relay/setup.sh | sudo bash
#
# It prints the FLUTTERWAVE_PROXY_URL to put in Render and the address to add
# in Flutterwave. Safe to run again (keeps the same password).
set -euo pipefail

PORT=8888
PASSFILE=/etc/tinyproxy/crest-pass
# Render's outbound address ranges (Render dashboard -> Connect -> Outbound).
RENDER_RANGES="74.220.48.0/24 74.220.56.0/24"

apt-get update -qq
DEBIAN_FRONTEND=noninteractive apt-get install -y -qq tinyproxy iptables-persistent curl >/dev/null

mkdir -p /etc/tinyproxy
if [ ! -s "$PASSFILE" ]; then
  tr -dc 'A-Za-z0-9' </dev/urandom | head -c 32 >"$PASSFILE"
  chmod 600 "$PASSFILE"
fi
PASS=$(cat "$PASSFILE")

# Only Flutterwave's API (and ipify, so the server can show which address
# Flutterwave sees) may be reached through the relay.
cat >/etc/tinyproxy/filter <<'EOF'
^api\.flutterwave\.com$
^api\.ipify\.org$
EOF

{
  echo "User tinyproxy"
  echo "Group tinyproxy"
  echo "Port $PORT"
  echo "Timeout 120"
  echo "MaxClients 50"
  echo "LogLevel Warning"
  echo "DisableViaHeader Yes"
  echo "BasicAuth crest $PASS"
  for r in $RENDER_RANGES; do echo "Allow $r"; done
  echo "ConnectPort 443"
  echo "Filter \"/etc/tinyproxy/filter\""
  echo "FilterExtended On"
  echo "FilterURLs Off"
  echo "FilterDefaultDeny Yes"
} >/etc/tinyproxy/tinyproxy.conf

systemctl enable tinyproxy >/dev/null 2>&1
systemctl restart tinyproxy

# Oracle's Ubuntu images block new ports in iptables: open the relay port to
# Render's ranges only.
for r in $RENDER_RANGES; do
  iptables -C INPUT -p tcp -s "$r" --dport "$PORT" -j ACCEPT 2>/dev/null ||
    iptables -I INPUT 1 -p tcp -s "$r" --dport "$PORT" -j ACCEPT
done
netfilter-persistent save >/dev/null 2>&1 || true

IP=$(curl -fsS https://api.ipify.org || hostname -I | awk '{print $1}')
echo
echo "================ CrestArena Flutterwave relay is running ================"
echo "1) In Flutterwave -> Settings -> IP Whitelisting, add:   $IP"
echo "2) In Render -> crestarena -> Environment, add:"
echo "     FLUTTERWAVE_PROXY_URL = http://crest:$PASS@$IP:$PORT"
echo "3) In Oracle Cloud, allow TCP port $PORT from 74.220.48.0/24 and 74.220.56.0/24"
echo "   (Networking -> Virtual cloud networks -> your VCN -> Security lists -> Add ingress rules)."
echo "=========================================================================="
