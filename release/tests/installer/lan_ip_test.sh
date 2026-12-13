#!/bin/bash
# The LAN IP (design 0.5 §1): the default route's; without a default route (a bare switch, a LAN with no gateway) the global IPv4
# address of an interface with carrier that is not loopback, a container's or a VM's bridge, nor a tunnel or VPN, a private one first,
# said in the plan; with none, a clear stop in en and es (audit 0.5 T10).
source "$(dirname "$0")/common.sh"
echo "the LAN IP"
plan() { (unset IP_LAN RED_LAN; LANG=${1:-C.UTF-8} tonatiuh install --plan 2>&1); }
# fakeip <route answer, or empty for none> <ip -4 -o addr show up scope global> [interfaces without carrier]: every interface named in
# the addresses is up with carrier (LOWER_UP) unless listed last
fakeip() {
  local links; links=$(printf '%b\n' "$2" | awk -v down=" ${3:-} " '{ f = index(down, " " $2 " ") ? "UP" : "UP,LOWER_UP"; printf "%s %s: <BROADCAST,MULTICAST,%s> mtu 1500\\n", $1, $2, f }')
  fake ip 'case "$*" in "-4 route get"*) [ -n "'"$1"'" ] || exit 2; echo "'"$1"'";; *"addr show"*) printf "'"$2"'\n";; "-o link show"*) printf "'"$links"'";; *) exit 1;; esac'
}
# what the machine has (lo, a container bridge and veth too, as a real one with Docker would)
addrs='1: lo    inet 127.0.0.1/8 scope host lo\n3: docker0    inet 198.51.100.1/24 brd 198.51.100.255 scope global docker0\n4: veth1a2b    inet 203.0.113.9/24 scope global veth1a2b\n2: eth0    inet 192.0.2.20/24 brd 192.0.2.255 scope global eth0'
setup debian-13; fakeip "192.0.2.1 via 192.0.2.254 dev eth0 src 192.0.2.10 uid 0" "$addrs"
s=$(plan); grep -q 'LAN: 192.0.2.10' <<<"$s" && ! grep -qi 'no default route' <<<"$s" && ok "with a default route: its address" || fail "route: $(grep -i 'lan\|route' <<<"$s")"
setup debian-13; fakeip "" "$addrs"
s=$(plan); grep -q 'LAN: 192.0.2.20' <<<"$s" && grep -q "No default route: using eth0's address, 192.0.2.20" <<<"$s" &&
  ok "no default route: the global address of an interface with carrier (eth0, not lo, docker0 nor a veth), and it says so" || fail "no route: $(grep -i 'lan\|route' <<<"$s")"
s=$(plan es_MX.UTF-8); grep -q 'Sin ruta por defecto: se usa la dirección de eth0, 192.0.2.20' <<<"$s" && ok "and in Spanish" || fail "no route, es: $(grep -i 'ruta' <<<"$s")"
# a VPN or a tunnel listed first (created before the NIC got its address) is never the LAN, private address or not
bad=
for vpn in tailscale0 wg0 tun0 zt3jnbkq ppp0 lxcbr0 incusbr0 lxdbr0 vboxnet0 vmnet8 cilium_host nerdctl0; do
  setup debian-13; fakeip "" "5: $vpn    inet 172.31.250.7/24 scope global $vpn\n2: eth0    inet 192.0.2.20/24 scope global eth0"
  s=$(plan); grep -q 'LAN: 192.0.2.20' <<<"$s" || bad="$bad $vpn"
done
[ -z "$bad" ] && ok "tailscale0, wg0, tun0, zt*, ppp0 and the LXC, Incus, LXD, VirtualBox, VMware, Cilium and nerdctl bridges before eth0: eth0" || fail "chosen before eth0:$bad"
setup debian-13; fakeip "" "1: lo    inet 127.0.0.1/8 scope host lo\n5: tailscale0    inet 198.51.100.7/32 scope global tailscale0"
s=$(plan); e=$?
[ $e != 0 ] && grep -q "IP_LAN=" <<<"$s" && ok "only a VPN up: stops, asking for IP_LAN" || fail "only a VPN: exit $e: $(tail -2 <<<"$s")"
setup debian-13; fakeip "" "2: lon0    inet 192.0.2.30/24 scope global lon0"
s=$(plan); grep -q 'LAN: 192.0.2.30' <<<"$s" && ok "lon0 is a normal interface: only lo is loopback" || fail "lon0: $(grep -i 'lan\|route\|IP_LAN' <<<"$s")"
setup debian-13; fakeip "" "2: eth0    inet 192.0.2.40/24 scope global eth0\n3: eth1    inet 192.0.2.20/24 scope global eth1" eth0
s=$(plan); grep -q 'LAN: 192.0.2.20' <<<"$s" && ok "an interface that is up but has no carrier (no cable) is passed over" || fail "no carrier: $(grep -i 'lan\|route' <<<"$s")"
setup debian-13; fakeip "" "2: eth1    inet 198.51.100.9/24 scope global eth1\n3: eth0    inet 172.31.250.20/24 scope global eth0"
s=$(plan); grep -q 'LAN: 172.31.250.20' <<<"$s" && ok "a private address first: the LAN's, not a public one listed before it" || fail "private first: $(grep -i 'lan\|route' <<<"$s")"
setup debian-13; fakeip "" "1: lo    inet 127.0.0.1/8 scope host lo\n3: docker0    inet 198.51.100.1/24 scope global docker0"
s=$(plan); e=$?
[ $e != 0 ] && grep -q "no default route and no IPv4 address on any interface that is up" <<<"$s" && ok "neither a route nor an address: stops, saying so" || fail "nothing: exit $e: $(tail -2 <<<"$s")"
s=$(plan es_MX.UTF-8); grep -q "no hay ruta por defecto ni dirección IPv4 en ninguna interfaz encendida" <<<"$s" && ok "and in Spanish" || fail "nothing, es: $(tail -2 <<<"$s")"
finish "the LAN IP"
