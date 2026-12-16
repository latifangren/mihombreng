#!/bin/sh
# Live routing matrix checklist (design §8, stage 6).
# Run ON the OpenWrt router (or Linux server) after each mode switch.
# Read-only: prints state, changes nothing. Pair with a real Wi-Fi
# client opening a NEW domain (not just IP/Telegram) per combination.
set -u
echo "== mihombreng live routing matrix probe =="
date
echo "-- processes --"
ps w | grep -E 'mihombreng|mihomo|AdGuard' | grep -v grep
echo "-- installed state --"
cat /run/mihombreng-routing-state.json 2>/dev/null; echo
echo "-- ip rule (2022 auto-route / 0x80 tproxy) --"
ip rule show | grep -E '2022|0x80|fwmark' || true
echo "-- route table 2022 --"
ip route show table 2022 2>/dev/null || true
echo "-- route table 80 --"
ip route show table 80 2>/dev/null || true
echo "-- nft own tables --"
nft list tables 2>/dev/null | grep -E 'mihombreng|fw4' || true
echo "-- fw4 accept_to_lan --"
nft list chain inet fw4 accept_to_lan 2>/dev/null || echo "(no fw4)"
echo "-- listeners 53/54/1053/7894/9090 --"
netstat -lnup 2>/dev/null | grep -E ':53 |:54 |:1053 |:7894 |:9090 ' || ss -lnup | grep -E ':53 |:54 |:1053 |:7894 |:9090 '
echo "-- DHCP option 6 / dnsmasq port (OpenWrt) --"
uci -q get dhcp.lan.dhcp_option; uci -q get dhcp.@dnsmasq[0].port; uci -q show firewall | grep -E 'device=' || true
echo "-- DNS probes via LAN resolver --"
for d in example.com gemini.google.com doubleclick.net connectivitycheck.gstatic.com; do
  nslookup "$d" 192.168.100.1 2>/dev/null | grep -A2 "Name:" | head -4
done
cat <<'EOF'
MANUAL CHECKLIST per combination (TUN, TUN+AGH, TProxy, TProxy+AGH,
Disable, Disable+AGH) and per transition (all mode pairs, AGH on/off,
forced-failure rollback, switch while core stopped):
[ ] Wi-Fi client lease carries correct DNS server
[ ] Wi-Fi client opens a NEW domain in browser
[ ] AGH filter proven in client path when agh_front (doubleclick -> 0.0.0.0)
[ ] No leftover state of previous mode (tables/rules/zone/sysctl above)
[ ] fw4 reload, core kill -9, controller restart, router reboot
EOF
