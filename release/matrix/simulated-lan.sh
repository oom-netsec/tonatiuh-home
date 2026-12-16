#!/bin/sh
# Inside the test VM: a fake LAN with simulated devices (a modem, a TP-Link and a phone, each in its own network
# namespace) and the default route towards it, so discovery and the installer see a home. The only way out to the internet is the
# laptop's proxy (10.0.2.100, on QEMU's network). Idempotent: it runs on every boot (cloud-init bootcmd).
set -u
S=/opt/simulados
ip link show simlan >/dev/null 2>&1 || { ip link add simlan type bridge && ip addr add 10.66.0.1/24 dev simlan; }
ip link set simlan up
# device <name> <ip> <last byte of the MAC> [simulator program and its arguments]
device() {
  n=$1 addr=$2 m=$3; shift 3
  [ -e "/run/netns/$n" ] || ip netns add "$n"
  if ! ip link show "s$n" >/dev/null 2>&1; then
    ip link add "s$n" type veth peer name eth0 netns "$n"
    ip link set "s$n" master simlan up
  fi
  # nsenter and not «ip -n»/«ip netns exec»: those mount /sys and SELinux (Fedora) denies it
  in_ns() { nsenter --net="/run/netns/$n" "$@"; }
  in_ns ip addr show dev eth0 | grep -q "$addr/24" || {
    in_ns ip link set eth0 address "00:00:5e:00:53:$m"
    in_ns ip addr add "$addr/24" dev eth0
    in_ns ip link set lo up
    in_ns ip link set eth0 up
    in_ns ip route add default via 10.66.0.1
  }
  if [ $# -gt 0 ] && ! pgrep -f "$2" >/dev/null; then
    # the redirections on the whole background job, not only on setsid: bash (Fedora's sh) keeps a shell for «cd && …», and that
    # shell must not hold the caller's output, or ssh never returns (verification 0.5c)
    (cd "$S" && exec setsid nsenter --net="/run/netns/$n" "$@") </dev/null >"/var/log/simulado-$n.log" 2>&1 &
  fi
}
device modem 10.66.0.254 fe python3 "$S/modem.py"
device tplink 10.66.0.10 0a python3 "$S/tplink.py" 80 8081
device telefono 10.66.0.11 0b
# the get: cells' fake Release (cell.sh puts it in $S/release first)
[ ! -d "$S/release" ] || device release 10.66.0.30 1e python3 "$S/release-server.py" "$S/release"
# the simulated LAN rules: it holds the default route (metric 1, ahead of DHCP's)
ip route replace default via 10.66.0.254 dev simlan metric 1
