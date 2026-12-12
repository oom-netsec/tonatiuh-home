#!/bin/bash
# The LAN IP (design 0.5 §1): the default route's; without a default route (a bare switch, a LAN with no gateway) the first global
# IPv4 address of an UP interface that is not loopback nor a container's, said in the plan; with neither, a clear stop in en and es.
source "$(dirname "$0")/common.sh"
echo "the LAN IP"
plan() { (unset IP_LAN RED_LAN; LANG=${1:-C.UTF-8} tonatiuh install --plan 2>&1); }
# ip -4 -o addr show up scope global: what the machine has (lo, a container bridge and veth too, as a real one with Docker would)
addrs='1: lo    inet 127.0.0.1/8 scope host lo\n3: docker0    inet 198.51.100.1/24 brd 198.51.100.255 scope global docker0\n4: veth1a2b    inet 203.0.113.9/24 scope global veth1a2b\n2: eth0    inet 192.0.2.20/24 brd 192.0.2.255 scope global eth0'
setup debian-13
fake ip 'case "$*" in "-4 route get"*) echo "192.0.2.1 via 192.0.2.254 dev eth0 src 192.0.2.10 uid 0";; *"addr show"*) printf "'"$addrs"'\n";; *) exit 1;; esac'
s=$(plan); grep -q 'LAN: 192.0.2.10' <<<"$s" && ! grep -qi 'no default route' <<<"$s" && ok "with a default route: its address" || fail "route: $(grep -i 'lan\|route' <<<"$s")"
setup debian-13
fake ip 'case "$*" in "-4 route get"*) exit 2;; *"addr show"*) printf "'"$addrs"'\n";; *) exit 1;; esac'
s=$(plan); grep -q 'LAN: 192.0.2.20' <<<"$s" && grep -q "No default route: using eth0's address, 192.0.2.20" <<<"$s" &&
  ok "no default route: the first global address of an UP interface (eth0, not lo, docker0 nor a veth), and it says so" || fail "no route: $(grep -i 'lan\|route' <<<"$s")"
s=$(plan es_MX.UTF-8); grep -q 'Sin ruta por defecto: se usa la dirección de eth0, 192.0.2.20' <<<"$s" && ok "and in Spanish" || fail "no route, es: $(grep -i 'ruta' <<<"$s")"
setup debian-13
fake ip 'case "$*" in "-4 route get"*) exit 2;; *"addr show"*) printf "1: lo    inet 127.0.0.1/8 scope host lo\n3: docker0    inet 198.51.100.1/24 scope global docker0\n";; *) exit 1;; esac'
s=$(plan); e=$?
[ $e != 0 ] && grep -q "no default route and no IPv4 address on any interface that is up" <<<"$s" && ok "neither a route nor an address: stops, saying so" || fail "nothing: exit $e: $(tail -2 <<<"$s")"
s=$(plan es_MX.UTF-8); grep -q "no hay ruta por defecto ni dirección IPv4 en ninguna interfaz encendida" <<<"$s" && ok "and in Spanish" || fail "nothing, es: $(tail -2 <<<"$s")"
finish "the LAN IP"
