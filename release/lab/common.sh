# shellcheck shell=bash disable=SC2034,SC2154  # sourced by lab.sh, which sets aqui and TARGET and reads what is set here
# Shared by lab.sh and the targets. Sourced, not run.
#
# The lab network: a point-to-point QEMU datagram link on the laptop's loopback ("labnet") joins the vendor system's LAN port to
# the lab host, a disposable Debian VM that runs release/matrix/simulated-lan.sh (the simulated modem, TP-Link and phone) with its
# labnet port in the same bridge, plus a DHCP client in its own namespace (MAC 00:00:5E:00:53:20). Every VM's other port is QEMU
# user networking with restrict=on: no route out, only forwarded ports on 127.0.0.1. The lab host alone reaches the internet,
# for its distribution's packages and container images, and only through release/matrix/proxy.py (public addresses only).
# Nothing is bridged to the laptop's interfaces, so nothing reaches the home LAN.

LAB=$HOME/.cache/tonatiuh-producto/lab
R=$LAB/run/$TARGET            # the run's scratch: disks, credentials, logs; deleted by «down»
VMCACHE=$HOME/.cache/tonatiuh-producto/vm
MATRIZ=$aqui/../matrix
CLIENT_MAC=00:00:5e:00:53:20
LAN_HOST=10.66.0.1            # the lab host on labnet (simulated-lan.sh's bridge)
LAN_VENDOR=10.66.0.2          # the vendor system's LAN address
proxy_env="http_proxy=http://10.0.2.100:3128 https_proxy=http://10.0.2.100:3128 HTTP_PROXY=http://10.0.2.100:3128 HTTPS_PROXY=http://10.0.2.100:3128 no_proxy=localhost,127.0.0.1 NO_PROXY=localhost,127.0.0.1"

libre() { python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])'; }
esperar() { # esperar <seconds> <command…>: until the command succeeds
  local hasta=$((SECONDS + $1)); shift
  until "$@" >/dev/null 2>&1; do [ $SECONDS -lt $hasta ] || return 1; sleep 5; done
}
pasa() { echo "  ✓ $TARGET: $*"; }
falla() { echo "  ✗ $TARGET: $*" >&2; return 1; }

# Ports and credentials are made once per run and kept in the run folder (mode 600), never in the repository.
estado() {
  mkdir -p "$R"; chmod 700 "$R"
  if [ ! -f "$R/run.env" ]; then
    g() { openssl rand -hex 12; }
    umask 077
    cat >"$R/run.env" <<EOF
LAB_RO_USER=lab-ro
LAB_RO_PASS=$(g)
LAB_ADMIN_PASS=$(g)
LAB_SNMP_COMMUNITY=$(g)
LAB_SNMP_AUTH=$(g)
LAB_SNMP_PRIV=$(g)
P_SSH=$(libre)
P_API=$(libre)
P_PROXY=$(libre)
P_LAN_A=$(libre)
P_LAN_B=$(libre)
EOF
  fi
  # shellcheck disable=SC1091
  . "$R/run.env"
}

# vm <name> <ram MB> <qemu args…>: a daemonized amd64 VM whose pid is in $R/<name>.pid and whose serial log is $R/<name>.log
vm() {
  local n=$1 ram=$2; shift 2
  qemu-system-x86_64 -enable-kvm -cpu host -m "$ram" -smp 2 -display none -daemonize -pidfile "$R/$n.pid" \
    -serial "${SERIAL:-file:$R/$n.log}" "$@"
}
# the two ends of labnet
labnet_vendor() { echo "dgram,id=lan,local.type=inet,local.host=127.0.0.1,local.port=$P_LAN_A,remote.type=inet,remote.host=127.0.0.1,remote.port=$P_LAN_B"; }
labnet_host() { echo "dgram,id=lan,local.type=inet,local.host=127.0.0.1,local.port=$P_LAN_B,remote.type=inet,remote.host=127.0.0.1,remote.port=$P_LAN_A"; }
# mgmt <guest port>: the vendor system's management port, forwarded to 127.0.0.1:$P_API, with no way out
mgmt() { echo "user,id=mgmt,restrict=on,hostfwd=tcp:127.0.0.1:$P_API-:$1"; }

H() { ssh -q -i "$R/key" -p "$P_SSH" -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o ConnectTimeout=10 -o BatchMode=yes root@127.0.0.1 "$@"; }

# labhost_up <ram MB> <extra packages…>: the Debian lab host with the simulated LAN on labnet and the packages it needs.
# LAB_HOST picks the matrix image (debian13-amd64 by default); LAB_HOST_PORT forwards 127.0.0.1:$P_API to that guest port.
labhost_up() {
  local ram=$1; shift
  local imagen=${LAB_HOST:-debian13-amd64} fwd=''
  local base=$VMCACHE/$imagen.qcow2
  [ -z "${LAB_HOST_PORT:-}" ] || fwd=",hostfwd=tcp:127.0.0.1:$P_API-:$LAB_HOST_PORT"
  "$MATRIZ/fetch.sh" "$imagen" >&2 || return 1   # also when cached: fetch.sh checks it against its pin on every use
  python3 -I "$MATRIZ/proxy.py" "$P_PROXY" </dev/null >/dev/null 2>"$R/proxy.log" &
  echo $! >"$R/proxy.pid"
  ssh-keygen -q -t ed25519 -N '' -f "$R/key"
  b64() { base64 -w0 "$1"; }
  cat >"$R/user-data" <<EOF
#cloud-config
disable_root: false
ssh_pwauth: false
users:
  - name: root
    ssh_authorized_keys: ["$(cat "$R/key.pub")"]
apt: {http_proxy: "http://10.0.2.100:3128", https_proxy: "http://10.0.2.100:3128"}
package_update: true
packages: [busybox, curl, jq $(printf ', %s' "$@")]
write_files:
  - {path: /opt/simulados/modem.py, encoding: b64, content: $(b64 "$aqui/../tests/modem.py")}
  - {path: /opt/simulados/tplink.py, encoding: b64, content: $(b64 "$aqui/../tests/tplink.py")}
  - {path: /usr/local/sbin/simulated-lan.sh, permissions: '0755', encoding: b64, content: $(b64 "$MATRIZ/simulated-lan.sh")}
  - path: /usr/local/sbin/labnet.sh
    permissions: '0755'
    content: |
      #!/bin/sh
      # the labnet port (MAC 00:00:5e:00:53:f1) joins simulated-lan.sh's bridge; the DHCP client gets its own namespace
      /usr/local/sbin/simulated-lan.sh
      p=\$(ip -o link | awk -F': ' 'tolower(\$0) ~ /00:00:5e:00:53:f1/ { print \$2 }')
      ip link set "\$p" master simlan up
      [ -e /run/netns/dhcpclient ] || ip netns add dhcpclient
      ip link show sdhcp >/dev/null 2>&1 || { ip link add sdhcp type veth peer name eth0 netns dhcpclient; ip link set sdhcp master simlan up; }
      nsenter --net=/run/netns/dhcpclient sh -c 'ip link set eth0 address $CLIENT_MAC; ip link set lo up; ip link set eth0 up'
bootcmd:
  - [sh, -c, "[ -e /etc/resolv.conf ] || echo 'nameserver 10.0.2.3' >/etc/resolv.conf"]
runcmd:
  - [sh, /usr/local/sbin/labnet.sh]
EOF
  printf 'instance-id: lab-%s-%s\nlocal-hostname: lab-host\n' "$TARGET" "$$" >"$R/meta-data"
  genisoimage -quiet -output "$R/seed.iso" -volid cidata -joliet -rock "$R/user-data" "$R/meta-data"
  qemu-img create -q -f qcow2 -F qcow2 -b "$base" "$R/labhost.qcow2" 20G
  vm labhost "$ram" -drive "file=$R/labhost.qcow2,if=virtio" -drive "file=$R/seed.iso,if=virtio,format=raw,readonly=on" \
    -netdev "user,id=n0,restrict=on,hostfwd=tcp:127.0.0.1:$P_SSH-:22$fwd,guestfwd=tcp:10.0.2.100:3128-cmd:nc 127.0.0.1 $P_PROXY" \
    -device virtio-net-pci,netdev=n0 -netdev "$(labnet_host)" -device virtio-net-pci,netdev=lan,mac=00:00:5e:00:53:f1 || return 1
  esperar 600 H true || falla "the lab host did not answer over SSH" || return 1
  H cloud-init status --wait >"$R/cloud-init.log" 2>&1 || { falla "the lab host's cloud-init failed (see $R/cloud-init.log)"; return 1; }
  H 'ip -o link show master simlan | grep -q 00:00:5e:00:53:f1 || ip -o link show master simlan' >/dev/null || falla "labnet is not in the simulated LAN"
}

# apt_repo <name> <key url> <key fingerprint> <deb line without signed-by>: a vendor's apt repository on the lab host, only if
# its signing key has the pinned fingerprint and the file holds no other key (the key is fetched through the proxy; apt then checks
# every package against it)
apt_repo() {
  local n=$1 url=$2 fpr=$3 linea=$4
  H "set -e; t=\$(mktemp); env $proxy_env curl -fsSL --max-time 60 -o \$t '$url'
     gpg --show-keys --with-colons \$t | awk -F: -v k=$fpr '\$1 == \"pub\" { c++; p = 1; next } \$1 == \"fpr\" && p { if (\$10 == k) e = 1; p = 0 } END { exit !(e && c == 1) }' ||
       { echo 'the $n key does not have the pinned fingerprint, or comes with other keys' >&2; exit 1; }
     gpg --dearmor <\$t >/usr/share/keyrings/lab-$n.gpg; rm -f \$t
     echo 'deb [signed-by=/usr/share/keyrings/lab-$n.gpg] $linea' >/etc/apt/sources.list.d/lab-$n.list" || { falla "the $n apt repository"; return 1; }
}

# dhcp_client: one DHCP exchange from the client namespace (busybox udhcpc, nothing configured); prints the leased address
dhcp_client() {
  H "nsenter --net=/run/netns/dhcpclient busybox udhcpc -i eth0 -n -q -f -t 10 -T 3 -x hostname:lab-client -s /bin/true 2>&1" |
    sed -n 's/.*lease of \([0-9.]*\) obtained.*/\1/p' | head -1
}

# down_all: stops what this run started. A pid file is trusted only while that pid is still one of this run's (after a reboot it
# may be anything): a qemu whose command line names this run's folder, or the proxy on this run's port
down_all() {
  local p pid proxy
  proxy=$(sed -n 's/^P_PROXY=//p' "$R/run.env" 2>/dev/null)
  for p in "$R"/*.pid; do
    [ -f "$p" ] || continue; pid=$(cat "$p"); [[ $pid =~ ^[0-9]+$ ]] || continue
    case " $(tr '\0' ' ' <"/proc/$pid/cmdline" 2>/dev/null)" in
      *qemu*" $R/"* | *qemu*"=$R/"* | *qemu*",$R/"* | *"/proxy.py ${proxy:-none} "*) kill "$pid" 2>/dev/null ;;
    esac
  done
  sleep 2
  rm -rf "$R"
}
