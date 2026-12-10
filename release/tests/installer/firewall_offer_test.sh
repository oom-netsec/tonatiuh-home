#!/bin/bash
# The firewall is OFFERED: without a yes it is not touched; with a yes, the rules for both ports, recorded; uninstalling removes them.
source "$(dirname "$0")/common.sh"
echo "firewall"
for c in firewalld ufw nftables iptables; do
  setup debian-13; with_docker; echo "$c" >"$STATE/firewall"
  tonatiuh instalar --plan 2>&1 | grep -q "cortafuegos: $c;" && ok "$c: detected" || fail "$c: not detected"
  printf 's\nn\n' >"$TONATIUH_TTY"   # yes to installing, no to the firewall
  tonatiuh instalar >/dev/null 2>&1 || fail "$c: install failed"
  ! grep -qE '^(firewall-cmd -q|ufw allow|nft add|iptables -I)' "$LOG" && ok "$c: with «no», no rules" || fail "$c: added rules without permission"
  setup debian-13; with_docker; echo "$c" >"$STATE/firewall"
  tonatiuh instalar --si >/dev/null 2>&1 || fail "$c: install --si failed"
  ! grep -qE '^(firewall-cmd -q|ufw allow|nft add|iptables -I)' "$LOG" && ok "$c: --si alone is not enough: never imposed" || fail "$c: --si added rules"
  setup debian-13; with_docker; echo "$c" >"$STATE/firewall"
  tonatiuh instalar --si --cortafuegos si >/dev/null 2>&1 || fail "$c: install --cortafuegos si failed"
  case $c in
    firewalld) want='^firewall-cmd -q --permanent --add-port=443/tcp' ;;
    ufw) want='^ufw allow 443/tcp' ;;
    nftables) want='^nft add rule inet filter input tcp dport 443 accept comment tonatiuh' ;;
    iptables) want='^iptables -I INPUT -p tcp --dport 443 -m comment --comment tonatiuh -j ACCEPT' ;;
  esac
  grep -qE "$want" "$LOG" && grep -qE "${want//443/80}" "$LOG" && ok "$c: with «yes», 443 and 80" || fail "$c: rules: $(grep -E 'firewall|ufw|nft|iptables' "$LOG" | tail -3)"
  grep -qE "\"type\": \"firewall\", \"value\": \"$c:([a-z]+ [a-z]+ [a-z]+:)?443/tcp\"" "$ROOT/install.json" && ok "$c: recorded" || fail "$c: not recorded"
  printf 'add rule inet filter input tcp dport 443 accept comment "tonatiuh" # handle 7\nadd rule inet filter input tcp dport 80 accept comment "tonatiuh" # handle 8\n' >"$STATE/nft"
  : >"$LOG"; tonatiuh desinstalar --si >/dev/null 2>&1 || fail "$c: uninstall failed"
  case $c in
    firewalld) want='^firewall-cmd -q --permanent --remove-port=443/tcp' ;;
    ufw) want='^ufw delete allow 443/tcp' ;;
    nftables) want='^nft delete rule inet filter input handle 7' ;;
    iptables) want='^iptables -D INPUT -p tcp --dport 443 -m comment --comment tonatiuh -j ACCEPT' ;;
  esac
  grep -qE "$want" "$LOG" && ok "$c: uninstalling removes them" || fail "$c: did not remove them: $(grep -E 'firewall|ufw|nft|iptables' "$LOG")"
done
finish firewall
