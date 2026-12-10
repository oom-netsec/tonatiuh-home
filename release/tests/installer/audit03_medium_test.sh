#!/bin/bash
# Audit 0.3, the installer's medium findings (I5-I13), each with what it must do now.
source "$(dirname "$0")/common.sh"
cd "$tmp" || exit 1
echo "audit 0.3: installer (medium)"
nft_con() { # ruleset file → a fake nft that prints it, and lists the chain from $ESTADO/nft
  cp "$1" "$ESTADO/reglas"
  falso nft 'case "$1 ${2:-}" in "list ruleset") cat "$ESTADO/reglas";; "-a list") cat "$ESTADO/nft" 2>/dev/null;; esac; exit 0'
}
# I5: nftables counts only with an input hook that drops, and the rule goes to that chain
preparar debian-13; con_docker
printf 'table ip nat {\n\tchain POSTROUTING {\n\t\ttype nat hook postrouting priority srcnat; policy accept;\n\t}\n}\ntable inet filter {\n\tchain input {\n\t\ttype filter hook input priority filter; policy accept;\n\t}\n}\n' >"$tmp/r1"; nft_con "$tmp/r1"
tonatiuh instalar --plan 2>&1 | grep -q 'cortafuegos: ninguno;' && bien "I5: Docker's nat rules and an accepting input are no firewall" || mal "I5: $(tonatiuh instalar --plan 2>&1 | grep cortafuegos)"
preparar debian-13; con_docker
printf 'table inet mio {\n\tchain entrada {\n\t\ttype filter hook input priority filter; policy drop;\n\t\tct state established accept\n\t}\n}\n' >"$tmp/r2"; nft_con "$tmp/r2"
tonatiuh instalar --si --cortafuegos si >/dev/null 2>&1 || mal "I5: install failed"
grep -q '^nft add rule inet mio entrada tcp dport 443 accept comment tonatiuh' "$LOG" && bien "I5: the rule goes to the chain that drops (inet mio entrada)" || mal "I5: $(grep '^nft add' "$LOG")"
printf 'table inet mio {\n\tchain entrada {\n\t\ttcp dport 443 accept comment "tonatiuh" # handle 7\n\t}\n}\n' >"$ESTADO/nft"; : >"$LOG"
tonatiuh desinstalar --si >/dev/null 2>&1
grep -q '^nft delete rule inet mio entrada handle 7' "$LOG" && bien "I5: and is removed from there" || mal "I5: $(grep '^nft' "$LOG")"
# I6: resuming after a cut gives a folder created but not yet owned its mode and owner
preparar debian-13; con_docker; mkdir -p "$RAIZ/datos"; chmod 755 "$RAIZ/datos"
printf '{"version": "0.1.0", "cosas": [\n  {"tipo": "dir", "valor": "%s"},\n  {"tipo": "dir", "valor": "%s"},\n  {"tipo": "dir", "valor": "%s"},\n]}\n' "$SIS/opt" "$RAIZ" "$RAIZ/datos" >"$RAIZ/instalacion.json"
tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1 || mal "I6: install failed"
[ "$(stat -c %a "$RAIZ/datos")" = 700 ] && grep -q "^chown 2001:2001 $RAIZ/datos\$" "$LOG" && bien "I6: resumed folder gets 700 and its owner" || mal "I6: $(stat -c %a "$RAIZ/datos") $(grep "chown.*datos" "$LOG")"
# I7: a failed update goes back to the version that worked; an older one is refused
preparar debian-13; con_docker
tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1 || mal "I7: install failed"
cp -r "$PAQ" "$tmp/nuevo"; sed -i 's/^version=.*/version=0.2.0/' "$tmp/nuevo/version.txt"; cp "$PAQ/tonatiuh-imagenes-0.1.0.tar" "$tmp/nuevo/tonatiuh-imagenes-0.2.0.tar"
echo "# 0.2.0" >>"$tmp/nuevo/compose.yml"; cp "$RAIZ/compose/compose.yml" "$tmp/compose.antes"; cp "$RAIZ/tonatiuh.env" "$tmp/env.antes"
sed -i '3i case "$*" in compose*" up "*) [ -f "$ESTADO/falla-up" ] && { rm -f "$ESTADO/falla-up"; exit 1; };; esac' "$FALSOS/docker"
touch "$ESTADO/falla-up"; : >"$LOG"
tonatiuh actualizar "$tmp/nuevo" --si >"$tmp/s" 2>&1 </dev/null && mal "I7: a failed start should fail the update"
diff -q "$RAIZ/compose/compose.yml" "$tmp/compose.antes" >/dev/null && diff -q "$RAIZ/tonatiuh.env" "$tmp/env.antes" >/dev/null && [ "$(grep -c 'compose .* up ' "$LOG")" -ge 2 ] &&
  bien "I7: failed update: back to 0.1.0 and started again" || mal "I7: $(tail -3 "$tmp/s"); $(grep TONATIUH_VERSION "$RAIZ/tonatiuh.env")"
sed -i 's/:0.1.0 /:0.2.0 /' "$tmp/nuevo/imagenes-amd64.txt"; : >"$LOG"
tonatiuh actualizar "$tmp/nuevo" --si >"$tmp/s" 2>&1 </dev/null || mal "I7: the update failed: $(tail -2 "$tmp/s")"
grep -q '^docker rmi tonatiuh-producto/nucleo:0.1.0' "$LOG" && ! grep -q 'nucleo:0.1.0' "$RAIZ/instalacion.json" && grep -q 'nucleo:0.2.0' "$RAIZ/instalacion.json" &&
  bien "I7: after a good update the old images go, also from the manifest" || mal "I7: $(grep rmi "$LOG" | head -2)"
sed -i 's/^version=.*/version=0.0.9/' "$tmp/nuevo/version.txt"; cp "$RAIZ/tonatiuh.env" "$tmp/env.antes"
tonatiuh actualizar "$tmp/nuevo" >"$tmp/s" 2>&1 </dev/null && mal "I7: a downgrade should be refused"
diff -q "$RAIZ/tonatiuh.env" "$tmp/env.antes" >/dev/null && grep -q '0.0.9' "$tmp/s" && bien "I7: an older version is refused" || mal "I7: downgrade: $(cat "$tmp/s")"
# I8: a port already open stays open after uninstalling; iptables never doubles the rule
for c in firewalld ufw; do
  preparar debian-13; con_docker; echo "$c" >"$ESTADO/cortafuegos"
  falso firewall-cmd '[ "$1" = --state ] && exit 0; case "$*" in *--query-port=443/tcp*) exit 0;; *--query-port=*) exit 1;; esac; exit 0'
  falso ufw 'case "$1" in status) echo "Status: active"; echo; echo "443/tcp                    ALLOW       Anywhere";; esac; exit 0'
  tonatiuh instalar --si --cortafuegos si >/dev/null 2>&1 || mal "I8: $c install failed"
  : >"$LOG"; tonatiuh desinstalar --si >/dev/null 2>&1
  ! grep -qE 'remove-port=443|delete allow 443' "$LOG" && grep -qE 'remove-port=80/|delete allow 80/' "$LOG" && bien "I8: $c: 443 was already open and stays; 80 is closed" || mal "I8: $c: $(grep -E 'remove|delete' "$LOG")"
done
preparar debian-13; con_docker; echo iptables >"$ESTADO/cortafuegos"
falso iptables 'case "$1" in -S) echo "-P INPUT DROP";; -I) echo "$*" | sed "s/^-I/-A/" >>"$ESTADO/ipt";; -C) grep -qxF -- "$(echo "$*" | sed "s/^-C/-A/")" "$ESTADO/ipt" 2>/dev/null;; esac'
tonatiuh instalar --si --cortafuegos si >/dev/null 2>&1; tonatiuh instalar --si --cortafuegos si >/dev/null 2>&1
[ "$(grep -c -- '--dport 443 ' "$ESTADO/ipt")" = 1 ] && bien "I8: installing twice leaves one iptables rule" || mal "I8: $(grep -c -- '--dport 443 ' "$ESTADO/ipt") rules"
# I9: a rootless Podman user's containers keep the engine
preparar fedora-45; : >"$ESTADO/paquetes"
falso dnf 'case "$1" in install) echo 5.4.0 >"$ESTADO/podman";; esac; exit 0'
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1 || mal "I9: install failed"
mkdir -p "$SIS/home/ana/.local/share/containers/storage/overlay-containers"; echo '[{"id":"0123abcd","names":["suyo"]}]' >"$SIS/home/ana/.local/share/containers/storage/overlay-containers/containers.json"
: >"$LOG"; tonatiuh desinstalar --si >"$tmp/s" 2>&1
grep -q 'El motor se queda' "$tmp/s" && ! grep -q '^dnf remove' "$LOG" && bien "I9: a rootless user's containers keep Podman" || mal "I9: $(grep -E 'motor|dnf' "$tmp/s" "$LOG")"
# I10: MQTT 1883 only on the host; the other ports can be limited to private networks
grep -q '"127.0.0.1:${PUERTO_MQTT:-1883}:1883/tcp"' "$REPO/release/compose/compose.yml" && ! grep -q '0.0.0.0:${PUERTO_MQTT:-1883}' "$REPO/release/compose/compose.yml" && bien "I10: 1883 published on 127.0.0.1 only" || mal "I10: 1883 still public"
preparar debian-13; con_docker; falso ip 'case "$*" in *"addr show"*) echo "2: eth0    inet 203.0.113.10/24 brd 203.0.113.255 scope global eth0";; *) exit 1;; esac'
falso iptables 'echo "$*" >>"$ESTADO/ipt"; case "$1" in -S) echo "-P INPUT ACCEPT";; -C) exit 1;; esac; case "$*" in *" -C "*) exit 1;; esac; exit 0'
falso ip6tables 'echo "$*" >>"$ESTADO/ipt6"; case "$*" in *" -C "*) exit 1;; esac; exit 0'
tonatiuh instalar --si --cortafuegos no --limitar si >"$tmp/s" 2>&1 || mal "I10: install --limitar si failed: $(tail -2 "$tmp/s")"
# in the raw table, before any engine's DNAT: the same for Docker and Podman, and for IPv6
grep -q -- '-t raw -I PREROUTING -p udp --dport 5514 -m addrtype --dst-type LOCAL -j TONATIUH-PRIVADAS' "$ESTADO/ipt" &&
  grep -q -- '--dport 8883 ' "$ESTADO/ipt" && grep -q -- '-t raw -A TONATIUH-PRIVADAS -j DROP' "$ESTADO/ipt" && grep -q 'tonatiuh limit$' "$SIS/etc/systemd/system/tonatiuh.service" &&
  bien "I10: --limitar si: 5514/udp, 8555 and 8883 only from private networks, again on every start" || mal "I10: $(head -5 "$ESTADO/ipt" 2>/dev/null)"
grep -q -- '-t raw -I PREROUTING -p tcp --dport 8555 -m addrtype --dst-type LOCAL -j TONATIUH-PRIVADAS' "$ESTADO/ipt6" && grep -q -- '-s fc00::/7 -j RETURN' "$ESTADO/ipt6" &&
  bien "I10: and for IPv6 (ip6tables, ULA and link-local count as private)" || mal "I10: IPv6: $(head -3 "$ESTADO/ipt6" 2>/dev/null)"
: >"$ESTADO/ipt"; : >"$ESTADO/ipt6"; tonatiuh desinstalar --si >/dev/null 2>&1
grep -q -- '-t raw -D PREROUTING -p udp --dport 5514' "$ESTADO/ipt" && grep -q -- '-t raw -X TONATIUH-PRIVADAS' "$ESTADO/ipt" && grep -q -- '-t raw -X TONATIUH-PRIVADAS' "$ESTADO/ipt6" &&
  bien "I10: uninstalling removes the limit (both families)" || mal "I10: $(cat "$ESTADO/ipt")"
preparar fedora-45; echo 5.4.0 >"$ESTADO/podman"; falso ip 'case "$*" in *"addr show"*) echo "2: eth0    inet 203.0.113.10/24 brd 203.0.113.255 scope global eth0";; *) exit 1;; esac'
falso iptables 'echo "$*" >>"$ESTADO/ipt"; case "$*" in *" -C "*|-C*) exit 1;; esac; exit 0'
tonatiuh instalar --si --cortafuegos no --limitar si >"$tmp/s" 2>&1 && grep -q -- '--dport 5514 ' "$ESTADO/ipt" && bien "I10: --limitar works with Podman too" || mal "I10: podman: $(tail -2 "$tmp/s")"
preparar debian-13; con_docker; falso ip 'case "$*" in *"addr show"*) echo "2: eth0    inet 203.0.113.10/24 brd 203.0.113.255 scope global eth0";; *) exit 1;; esac'; printf 's\nn\n' >"$TONATIUH_TTY"
tonatiuh instalar --cortafuegos no >"$tmp/s" 2>&1
grep -q 'redes privadas' "$tmp/s" && bien "I10: with a public IP, the limit is offered" || mal "I10: not offered: $(tail -4 "$tmp/s")"
# I11: editing tonatiuh.env and «recuperar» reaches the services' configuration
preparar debian-13; con_docker
tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1 || mal "I11: install failed"
sed -i -e 's/^IP_LAN=.*/IP_LAN=192.0.2.20/' -e 's|^TZ=.*|TZ=Etc/GMT+6|' -e 's|^RED_LAN=.*|RED_LAN=192.0.2.0/25|' "$RAIZ/tonatiuh.env"
grep -q '^RED_LAN=' "$RAIZ/tonatiuh.env" || mal "I11: RED_LAN is not in tonatiuh.env"
tonatiuh recuperar >/dev/null 2>&1
grep -q '"192.0.2.20"' "$RAIZ/config/nucleo.json" && grep -q '"Etc/GMT+6"' "$RAIZ/config/nucleo.json" && grep -q '"192.0.2.20"' "$RAIZ/config/ejecutor.json" &&
  grep -q '"192.0.2.0/25"' "$RAIZ/config/ejecutor.json" && ! grep -q '"192.0.2.10"' "$RAIZ"/config/*.json && bien "I11: IP, zone and LAN reach the configuration" || mal "I11: $(grep -h '192.0.2\|zona' "$RAIZ"/config/*.json)"
# I12: without Avahi the descubridor answers tonatiuh.local, so the firewall offer includes mDNS
preparar debian-13; con_docker; echo ufw >"$ESTADO/cortafuegos"
tonatiuh instalar --si --cortafuegos si >/dev/null 2>&1
grep -q '^ufw allow 5353/udp' "$LOG" && bien "I12: without Avahi, 5353/udp is opened too" || mal "I12: $(grep '^ufw allow' "$LOG")"
: >"$LOG"; tonatiuh desinstalar --si >/dev/null 2>&1
grep -q '^ufw delete allow 5353/udp' "$LOG" && bien "I12: and closed on uninstall" || mal "I12: $(grep '^ufw' "$LOG")"
# I13: a backup pauses every service, and an interrupted one starts them again
preparar debian-13; con_docker
tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1 || mal "I13: install failed"
falso tar 'kill -INT "$PPID"; exit 130'
: >"$LOG"; tonatiuh respaldar >/dev/null 2>&1
grep -qE '^docker compose .* stop$' "$LOG" && grep -qE '^docker compose .* start$' "$LOG" && bien "I13: all services stop, and start again after an interruption" || mal "I13: $(grep compose "$LOG")"
fin "audit 0.3: installer (medium)"
