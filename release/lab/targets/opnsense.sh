# OPNsense (the official nano image) in a VM. Its first NIC is LAN on labnet (Dnsmasq DHCP); its second is WAN, the restricted
# management port with the web API on 443. On first boot it is configured from its serial console (console.py) with
# opnsense/lab.php: LAN address and DHCP range, a per-run root password, and a reader user with an API key.
# OPNsense privileges are per page and API path, not read or write: the reader gets "Status: Interfaces" and the Dnsmasq
# privilege, the only one that covers DHCP leases, and which also allows changing Dnsmasq. Everything else is refused.
# shellcheck shell=bash disable=SC2034,SC2154  # sourced by lab.sh: it sets aqui and reads RAM_MB, DISK_MB, up and smoke
RAM_MB=1024       # the VM; plus the lab host (1024)
DISK_MB=3600      # the unpacked image (3.2 GB, cached once), the run's overlay and the lab host's overlay

api() { # api <key:secret> <path> [curl args…]: the API over the forwarded WAN port (the box's own self-signed certificate)
  local k=$1 p=$2; shift 2
  curl -fsSk --max-time 20 -u "$k" "https://127.0.0.1:$P_API/api/$p" "$@"
}

codigo() { api "$@" -o /dev/null -w '%{http_code}' -H 'Content-Type: application/json' 2>/dev/null; }   # the HTTP status, also for a refusal

up() {
  local bz base
  bz=$("$aqui/fetch.sh" opnsense) || return 1
  base=${bz%.bz2}
  # unpacked from the verified download, and on every use compared with it again: kept only if it is still exactly that
  [ -f "$base" ] && bunzip2 -kc "$bz" | cmp -s - "$base" || { bunzip2 -kc "$bz" >"$base.part" && mv "$base.part" "$base"; } || { falla "could not unpack the image"; return 1; }
  qemu-img create -q -f qcow2 -F raw -b "$base" "$R/opnsense.qcow2" || return 1
  labhost_up 1024 || return 1
  SERIAL=chardev:con vm opnsense "$RAM_MB" -chardev "socket,id=con,path=$R/console.sock,server=on,wait=off,logfile=$R/opnsense.log" \
    -drive "file=$R/opnsense.qcow2,if=virtio" \
    -netdev "$(labnet_vendor)" -device virtio-net-pci,netdev=lan,mac=00:00:5e:00:53:f2 \
    -netdev "$(mgmt 443)" -device virtio-net-pci,netdev=mgmt || return 1
  {
    echo "wait 900 login:"
    echo "sendline root"; echo "wait 30 Password:"; echo "sendline opnsense"
    echo "wait 120 Enter an option:"; echo "sendline 8"; echo "wait 30 :~ #"
    echo "sendline exec /bin/sh"; echo "sleep 2"
    echo "sendline cat > /tmp/lab.php <<'LABEOF'"
    sed 's/^/sendline /; s/^sendline $/sendline/' "$aqui/opnsense/lab.php"
    echo "sendline LABEOF"
    echo "sendline /usr/local/bin/php /tmp/lab.php $LAN_VENDOR 10.66.0.100 10.66.0.150 $LAB_RO_USER $LAB_RO_PASS $LAB_ADMIN_PASS; echo RC=\$?"
    echo "wait 120 RC=0"
    echo "sendline rm /tmp/lab.php; reboot"
  } >"$R/console.txt"
  python3 -I "$aqui/console.py" "$R/console.sock" "$R/console.log" "$R/console.txt" || { falla "the console script stopped (see $R/console.log)"; return 1; }
  read -r OPN_KEY OPN_SECRET < <(tr -d '\r' <"$R/console.log" | awk '$1 == "LABKEY" { print $2, $3 }' | tail -1)
  [ -n "${OPN_SECRET:-}" ] || { falla "no API key came back"; return 1; }
  printf 'OPN_KEY=%s\nOPN_SECRET=%s\n' "$OPN_KEY" "$OPN_SECRET" >>"$R/run.env"
  esperar 900 api "$OPN_KEY:$OPN_SECRET" interfaces/overview/interfaces_info || { falla "the API does not answer after the reboot"; return 1; }
  pasa "up: OPNsense answers its API on 127.0.0.1:$P_API"
}

smoke() {
  local k="$OPN_KEY:$OPN_SECRET" ip
  api "$k" interfaces/overview/interfaces_info | jq -e --arg ip "$LAN_VENDOR" '[.. | strings | select(startswith($ip + "/"))] | length > 0' >/dev/null &&
    pasa "interfaces/overview: LAN is $LAN_VENDOR" || falla "interfaces overview" || return 1
  ip=$(dhcp_client); [ -n "$ip" ] || { falla "the simulated client got no lease"; return 1; }
  arrendado() { api "$k" dnsmasq/leases/search | jq -e --arg m "$CLIENT_MAC" '[.rows[].hwaddr | ascii_downcase] | index($m) != null'; }
  esperar 30 arrendado && pasa "dnsmasq/leases/search: the simulated client's lease ($ip, $CLIENT_MAC)" || falla "the lease is not listed" || return 1
  # outside its privileges, the key gets 403: firewall rules and system information
  [ "$(codigo "$k" firewall/filter/add_rule -X POST -d '{}')" = 403 ] &&
    pasa "a write outside its privileges is refused (403)" || falla "firewall/filter/add_rule was not refused" || return 1
  [ "$(codigo "$k" diagnostics/system/system_information)" = 403 ] &&
    pasa "a read outside its privileges is refused (403)" || falla "system information was not refused" || return 1
  [ "$(codigo "$OPN_KEY:wrong" interfaces/overview/interfaces_info)" = 401 ] &&
    pasa "a wrong secret is refused (401)" || falla "a wrong secret was not refused" || return 1
  echo "  · $TARGET: note: the Dnsmasq privilege, the only one with the leases, also allows changing Dnsmasq"
}
