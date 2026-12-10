#!/bin/sh
# Dentro de la VM de prueba: una LAN de mentira con aparatos simulados (un módem, un TP-Link y un teléfono, cada uno en su espacio
# de red) y la ruta por defecto hacia ella, para que el descubridor y el instalador vean una casa. La salida a internet es solo el
# proxy de la laptop (10.0.2.100, en la red de QEMU). Idempotente: corre en cada arranque (cloud-init bootcmd).
set -u
S=/opt/simulados
ip link show simlan >/dev/null 2>&1 || { ip link add simlan type bridge && ip addr add 10.66.0.1/24 dev simlan; }
ip link set simlan up
# uno <nombre> <ip> <último byte de la MAC> [programa del simulador y sus argumentos]
uno() {
  n=$1 dir=$2 m=$3; shift 3
  [ -e "/run/netns/$n" ] || ip netns add "$n"
  if ! ip link show "s$n" >/dev/null 2>&1; then
    ip link add "s$n" type veth peer name eth0 netns "$n"
    ip link set "s$n" master simlan up
  fi
  # nsenter y no «ip -n»/«ip netns exec»: esos montan /sys y SELinux (Fedora) lo niega
  en() { nsenter --net="/run/netns/$n" "$@"; }
  en ip addr show dev eth0 | grep -q "$dir/24" || {
    en ip link set eth0 address "00:00:5e:00:53:$m"
    en ip addr add "$dir/24" dev eth0
    en ip link set lo up
    en ip link set eth0 up
    en ip route add default via 10.66.0.1
  }
  if [ $# -gt 0 ] && ! pgrep -f "$2" >/dev/null; then
    (cd "$S" && setsid nsenter --net="/run/netns/$n" "$@" </dev/null >"/var/log/simulado-$n.log" 2>&1 &)
  fi
}
uno modem 10.66.0.254 fe python3 "$S/modem.py"
uno tplink 10.66.0.10 0a python3 "$S/tplink.py" 80 8081
uno telefono 10.66.0.11 0b
# la LAN simulada manda: es la de la ruta por defecto (métrica 1, antes que la de DHCP)
ip route replace default via 10.66.0.254 dev simlan metric 1
