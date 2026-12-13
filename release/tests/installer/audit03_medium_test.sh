#!/bin/bash
# Audit 0.3, the installer's medium findings (I5-I13), each with what it must do now.
source "$(dirname "$0")/common.sh"
cd "$tmp" || exit 1
echo "audit 0.3: installer (medium)"
nft_with() { # ruleset file → a fake nft that prints it, and lists the chain from $STATE/nft
  cp "$1" "$STATE/rules"
  fake nft 'case "$1 ${2:-}" in "list ruleset") cat "$STATE/rules";; "-a list") cat "$STATE/nft" 2>/dev/null;; esac; exit 0'
}
# I5: nftables counts only with an input hook that drops, and the rule goes to that chain
setup debian-13; with_docker
printf 'table ip nat {\n\tchain POSTROUTING {\n\t\ttype nat hook postrouting priority srcnat; policy accept;\n\t}\n}\ntable inet filter {\n\tchain input {\n\t\ttype filter hook input priority filter; policy accept;\n\t}\n}\n' >"$tmp/r1"; nft_with "$tmp/r1"
tonatiuh instalar --plan 2>&1 | grep -q 'cortafuegos: ninguno;' && ok "I5: Docker's nat rules and an accepting input are no firewall" || fail "I5: $(tonatiuh instalar --plan 2>&1 | grep cortafuegos)"
setup debian-13; with_docker
printf 'table inet mio {\n\tchain entrada {\n\t\ttype filter hook input priority filter; policy drop;\n\t\tct state established accept\n\t}\n}\n' >"$tmp/r2"; nft_with "$tmp/r2"
tonatiuh instalar --si --cortafuegos si >/dev/null 2>&1 || fail "I5: install failed"
grep -q '^nft add rule inet mio entrada tcp dport 443 accept comment tonatiuh' "$LOG" && ok "I5: the rule goes to the chain that drops (inet mio entrada)" || fail "I5: $(grep '^nft add' "$LOG")"
printf 'table inet mio {\n\tchain entrada {\n\t\ttcp dport 443 accept comment "tonatiuh" # handle 7\n\t}\n}\n' >"$STATE/nft"; : >"$LOG"
tonatiuh desinstalar --si >/dev/null 2>&1
grep -q '^nft delete rule inet mio entrada handle 7' "$LOG" && ok "I5: and is removed from there" || fail "I5: $(grep '^nft' "$LOG")"
# I6: resuming after a cut gives a folder created but not yet owned its mode and owner
setup debian-13; with_docker; mkdir -p "$ROOT/data"; chmod 755 "$ROOT/data"
printf '{"version": "0.1.0", "items": [\n  {"type": "dir", "value": "%s"},\n  {"type": "dir", "value": "%s"},\n  {"type": "dir", "value": "%s"},\n]}\n' "$SYS/opt" "$ROOT" "$ROOT/data" >"$ROOT/install.json"
tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1 || fail "I6: install failed"
[ "$(stat -c %a "$ROOT/data")" = 700 ] && grep -q "^chown 2001:2001 $ROOT/data\$" "$LOG" && ok "I6: resumed folder gets 700 and its owner" || fail "I6: $(stat -c %a "$ROOT/data") $(grep "chown.*data" "$LOG")"
# I7: a failed update goes back to the version that worked; an older one is refused
setup debian-13; with_docker
tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1 || fail "I7: install failed"
cp -r "$PKG" "$tmp/new"; sed -i 's/^version=.*/version=0.2.0/' "$tmp/new/version.txt"; cp "$PKG/tonatiuh-images-0.1.0.tar" "$tmp/new/tonatiuh-images-0.2.0.tar"
echo "# 0.2.0" >>"$tmp/new/compose.yml"; resum "$tmp/new"; cp "$ROOT/compose/compose.yml" "$tmp/compose.before"; cp "$ROOT/tonatiuh.env" "$tmp/env.before"
sed -i '3i case "$*" in compose*" up "*) [ -f "$STATE/fail-up" ] && { rm -f "$STATE/fail-up"; exit 1; };; esac' "$FAKES/docker"
touch "$STATE/fail-up"; : >"$LOG"
tonatiuh actualizar "$tmp/new" --si >"$tmp/s" 2>&1 </dev/null && fail "I7: a failed start should fail the update"
diff -q "$ROOT/compose/compose.yml" "$tmp/compose.before" >/dev/null && diff -q "$ROOT/tonatiuh.env" "$tmp/env.before" >/dev/null && [ "$(grep -c 'compose .* up ' "$LOG")" -ge 2 ] &&
  ok "I7: failed update: back to 0.1.0 and started again" || fail "I7: $(tail -3 "$tmp/s"); $(grep TONATIUH_VERSION "$ROOT/tonatiuh.env")"
sed -i 's/:0.1.0 /:0.2.0 /' "$tmp/new/images-amd64.txt"; resum "$tmp/new"; : >"$LOG"
tonatiuh actualizar "$tmp/new" --si >"$tmp/s" 2>&1 </dev/null || fail "I7: the update failed: $(tail -2 "$tmp/s")"
grep -q '^docker rmi tonatiuh-product/core:0.1.0' "$LOG" && ! grep -q 'core:0.1.0' "$ROOT/install.json" && grep -q 'core:0.2.0' "$ROOT/install.json" &&
  ok "I7: after a good update the old images go, also from the manifest" || fail "I7: $(grep rmi "$LOG" | head -2)"
sed -i 's/^version=.*/version=0.0.9/' "$tmp/new/version.txt"; resum "$tmp/new"; cp "$ROOT/tonatiuh.env" "$tmp/env.before"
tonatiuh actualizar "$tmp/new" >"$tmp/s" 2>&1 </dev/null && fail "I7: a downgrade should be refused"
diff -q "$ROOT/tonatiuh.env" "$tmp/env.before" >/dev/null && grep -q '0.0.9' "$tmp/s" && ok "I7: an older version is refused" || fail "I7: downgrade: $(cat "$tmp/s")"
# I8: a port already open stays open after uninstalling; iptables never doubles the rule
for c in firewalld ufw; do
  setup debian-13; with_docker; echo "$c" >"$STATE/firewall"
  fake firewall-cmd '[ "$1" = --state ] && exit 0; case "$*" in *--query-port=443/tcp*) exit 0;; *--query-port=*) exit 1;; esac; exit 0'
  fake ufw 'case "$1" in status) echo "Status: active"; echo; echo "443/tcp                    ALLOW       Anywhere";; esac; exit 0'
  tonatiuh instalar --si --cortafuegos si >/dev/null 2>&1 || fail "I8: $c install failed"
  : >"$LOG"; tonatiuh desinstalar --si >/dev/null 2>&1
  ! grep -qE 'remove-port=443|delete allow 443' "$LOG" && grep -qE 'remove-port=80/|delete allow 80/' "$LOG" && ok "I8: $c: 443 was already open and stays; 80 is closed" || fail "I8: $c: $(grep -E 'remove|delete' "$LOG")"
done
setup debian-13; with_docker; echo iptables >"$STATE/firewall"
fake iptables 'case "$1" in -S) echo "-P INPUT DROP";; -I) echo "$*" | sed "s/^-I/-A/" >>"$STATE/ipt";; -C) grep -qxF -- "$(echo "$*" | sed "s/^-C/-A/")" "$STATE/ipt" 2>/dev/null;; esac'
tonatiuh instalar --si --cortafuegos si >/dev/null 2>&1; tonatiuh instalar --si --cortafuegos si >/dev/null 2>&1
[ "$(grep -c -- '--dport 443 ' "$STATE/ipt")" = 1 ] && ok "I8: installing twice leaves one iptables rule" || fail "I8: $(grep -c -- '--dport 443 ' "$STATE/ipt") rules"
# I9: a rootless Podman user's containers keep the engine
setup fedora-45; : >"$STATE/packages"
fake dnf 'case "$1" in install) echo 5.4.0 >"$STATE/podman";; esac; exit 0'
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1 || fail "I9: install failed"
mkdir -p "$SYS/home/ana/.local/share/containers/storage/overlay-containers"; echo '[{"id":"0123abcd","names":["theirs"]}]' >"$SYS/home/ana/.local/share/containers/storage/overlay-containers/containers.json"
: >"$LOG"; tonatiuh desinstalar --si >"$tmp/s" 2>&1
grep -q 'El motor se queda' "$tmp/s" && ! grep -q '^dnf remove' "$LOG" && ok "I9: a rootless user's containers keep Podman" || fail "I9: $(grep -E 'motor|dnf' "$tmp/s" "$LOG")"
# I10: MQTT 1883 only on the host; the other ports can be limited to private networks
grep -q '"127.0.0.1:${MQTT_PORT:-1883}:1883/tcp"' "$REPO/release/compose/compose.yml" && ! grep -q '0.0.0.0:${MQTT_PORT:-1883}' "$REPO/release/compose/compose.yml" && ok "I10: 1883 published on 127.0.0.1 only" || fail "I10: 1883 still public"
setup debian-13; with_docker; fake ip 'case "$*" in *"addr show"*) echo "2: eth0    inet 203.0.113.10/24 brd 203.0.113.255 scope global eth0";; *) exit 1;; esac'
fake iptables 'echo "$*" >>"$STATE/ipt"; case "$1" in -S) echo "-P INPUT ACCEPT";; -C) exit 1;; esac; case "$*" in *" -C "*) exit 1;; esac; exit 0'
fake ip6tables 'echo "$*" >>"$STATE/ipt6"; case "$*" in *" -C "*) exit 1;; esac; exit 0'
tonatiuh instalar --si --cortafuegos no --limitar si >"$tmp/s" 2>&1 || fail "I10: install --limitar si failed: $(tail -2 "$tmp/s")"
# in the raw table, before any engine's DNAT: the same for Docker and Podman, and for IPv6
grep -q -- '-t raw -I PREROUTING -p udp --dport 5514 -m addrtype --dst-type LOCAL -j TONATIUH-PRIVATE' "$STATE/ipt" &&
  grep -q -- '--dport 8883 ' "$STATE/ipt" && grep -q -- '-t raw -A TONATIUH-PRIVATE -j DROP' "$STATE/ipt" && grep -q 'tonatiuh limit$' "$SYS/etc/systemd/system/tonatiuh.service" &&
  ok "I10: --limitar si: 5514/udp, 8555 and 8883 only from private networks, again on every start" || fail "I10: $(head -5 "$STATE/ipt" 2>/dev/null)"
grep -q -- '-t raw -I PREROUTING -p tcp --dport 8555 -m addrtype --dst-type LOCAL -j TONATIUH-PRIVATE' "$STATE/ipt6" && grep -q -- '-s fc00::/7 -j RETURN' "$STATE/ipt6" &&
  ok "I10: and for IPv6 (ip6tables, ULA and link-local count as private)" || fail "I10: IPv6: $(head -3 "$STATE/ipt6" 2>/dev/null)"
: >"$STATE/ipt"; : >"$STATE/ipt6"; tonatiuh desinstalar --si >/dev/null 2>&1
grep -q -- '-t raw -D PREROUTING -p udp --dport 5514' "$STATE/ipt" && grep -q -- '-t raw -X TONATIUH-PRIVATE' "$STATE/ipt" && grep -q -- '-t raw -X TONATIUH-PRIVATE' "$STATE/ipt6" &&
  ok "I10: uninstalling removes the limit (both families)" || fail "I10: $(cat "$STATE/ipt")"
setup fedora-45; echo 5.4.0 >"$STATE/podman"; fake ip 'case "$*" in *"addr show"*) echo "2: eth0    inet 203.0.113.10/24 brd 203.0.113.255 scope global eth0";; *) exit 1;; esac'
fake iptables 'echo "$*" >>"$STATE/ipt"; case "$*" in *" -C "*|-C*) exit 1;; esac; exit 0'
tonatiuh instalar --si --cortafuegos no --limitar si >"$tmp/s" 2>&1 && grep -q -- '--dport 5514 ' "$STATE/ipt" && ok "I10: --limitar works with Podman too" || fail "I10: podman: $(tail -2 "$tmp/s")"
setup debian-13; with_docker; fake ip 'case "$*" in *"addr show"*) echo "2: eth0    inet 203.0.113.10/24 brd 203.0.113.255 scope global eth0";; *) exit 1;; esac'; printf 's\nn\n' >"$TONATIUH_TTY"
tonatiuh instalar --cortafuegos no >"$tmp/s" 2>&1
grep -q 'redes privadas' "$tmp/s" && ok "I10: with a public IP, the limit is offered" || fail "I10: not offered: $(tail -4 "$tmp/s")"
# I11: editing tonatiuh.env and «recover» reaches the services' configuration
setup debian-13; with_docker
tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1 || fail "I11: install failed"
sed -i -e 's/^IP_LAN=.*/IP_LAN=192.0.2.20/' -e 's|^TZ=.*|TZ=Asia/Kolkata|' -e 's|^LAN_NETWORK=.*|LAN_NETWORK=192.0.2.0/25|' "$ROOT/tonatiuh.env"
grep -q '^LAN_NETWORK=' "$ROOT/tonatiuh.env" || fail "I11: LAN_NETWORK is not in tonatiuh.env"
tonatiuh recuperar >/dev/null 2>&1
grep -q '"192.0.2.20"' "$ROOT/config/core.json" && grep -q '"Asia/Kolkata"' "$ROOT/config/core.json" && grep -q '"192.0.2.20"' "$ROOT/config/executor.json" &&
  grep -q '"192.0.2.0/25"' "$ROOT/config/executor.json" && ! grep -q '"192.0.2.10"' "$ROOT"/config/*.json && ok "I11: IP, zone and LAN reach the configuration" || fail "I11: $(grep -h '192.0.2\|zona' "$ROOT"/config/*.json)"
# I12: without Avahi discovery answers tonatiuh.local, so the firewall offer includes mDNS
setup debian-13; with_docker; echo ufw >"$STATE/firewall"
tonatiuh instalar --si --cortafuegos si >/dev/null 2>&1
grep -q '^ufw allow 5353/udp' "$LOG" && ok "I12: without Avahi, 5353/udp is opened too" || fail "I12: $(grep '^ufw allow' "$LOG")"
: >"$LOG"; tonatiuh desinstalar --si >/dev/null 2>&1
grep -q '^ufw delete allow 5353/udp' "$LOG" && ok "I12: and closed on uninstall" || fail "I12: $(grep '^ufw' "$LOG")"
# I13: a backup pauses every service, and an interrupted one starts them again
setup debian-13; with_docker
tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1 || fail "I13: install failed"
fake tar 'kill -INT "$PPID"; exit 130'
: >"$LOG"; tonatiuh respaldar >/dev/null 2>&1
grep -qE '^docker compose .* stop$' "$LOG" && grep -qE '^docker compose .* start$' "$LOG" && ok "I13: all services stop, and start again after an interruption" || fail "I13: $(grep compose "$LOG")"
finish "audit 0.3: installer (medium)"
