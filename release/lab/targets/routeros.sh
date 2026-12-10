# MikroTik RouterOS 7 CHR (the official image) in a VM: ether1 is management (the restricted user-mode port, REST over the
# www service), ether2 is on labnet with a DHCP server. Configured over its own REST API on first boot (admin starts with no
# password): a read-only group and user, then admin gets a per-run password. The free CHR licence (1 Mbit/s) is enough here.
# shellcheck shell=bash disable=SC2034,SC2154  # sourced by lab.sh: it sets aqui and reads RAM_MB, DISK_MB, up and smoke
RAM_MB=256        # the VM; plus the lab host (1024)
DISK_MB=200       # the unpacked image (128 MB) and the lab host's overlay

rest() { # rest <user:pass> <method> <path> [json]: the REST call; fails on an HTTP error
  curl -fsS --max-time 20 -u "$1" -X "$2" "http://127.0.0.1:$P_API/rest/$3" -H 'Content-Type: application/json' ${4:+-d "$4"}
}

up() {
  local zip a="admin:"
  zip=$("$aqui/fetch.sh" routeros) || return 1
  unzip -p "$zip" '*.img' >"$R/chr.img" && [ -s "$R/chr.img" ] || { falla "could not unpack the image"; return 1; }
  labhost_up 1024 || return 1
  vm routeros "$RAM_MB" -drive "file=$R/chr.img,if=virtio,format=raw" \
    -netdev "$(mgmt 80)" -device virtio-net-pci,netdev=mgmt \
    -netdev "$(labnet_vendor)" -device virtio-net-pci,netdev=lan,mac=00:00:5e:00:53:f2 || return 1
  esperar 300 rest "$a" GET system/resource || { falla "REST does not answer (see $R/routeros.log)"; return 1; }
  rest "$a" POST system/identity/set '{"name":"lab-routeros"}' >/dev/null &&
  rest "$a" PUT user/group '{"name":"lab-read","policy":"read,api,rest-api"}' >/dev/null &&
  rest "$a" PUT user "{\"name\":\"$LAB_RO_USER\",\"group\":\"lab-read\",\"password\":\"$LAB_RO_PASS\"}" >/dev/null &&
  rest "$a" PUT ip/address "{\"address\":\"$LAN_VENDOR/24\",\"interface\":\"ether2\"}" >/dev/null &&
  rest "$a" PUT ip/pool '{"name":"lab","ranges":"10.66.0.100-10.66.0.150"}' >/dev/null &&
  rest "$a" PUT ip/dhcp-server/network "{\"address\":\"10.66.0.0/24\",\"gateway\":\"$LAN_VENDOR\"}" >/dev/null &&
  rest "$a" PUT ip/dhcp-server '{"name":"lab","interface":"ether2","address-pool":"lab","disabled":"no"}' >/dev/null ||
    { falla "configuring over REST"; return 1; }
  # changing the password of the user making the call closes its session (400 "Session closed"): the new one is checked instead
  rest "$a" POST user/set "{\"numbers\":\"admin\",\"password\":\"$LAB_ADMIN_PASS\"}" >/dev/null 2>&1
  rest "admin:$LAB_ADMIN_PASS" GET system/identity >/dev/null || { falla "admin's password did not change"; return 1; }
  pasa "up: RouterOS answers REST on 127.0.0.1:$P_API"
}

smoke() {
  local u="$LAB_RO_USER:$LAB_RO_PASS" ip
  rest "$u" GET system/resource | jq -er .version >"$R/version" && pasa "system/resource: RouterOS $(cat "$R/version")" || falla "system/resource" || return 1
  rest "$u" GET interface | jq -e '[.[].name] | index("ether2") != null' >/dev/null && pasa "interface: ether1 and ether2" || falla "interface" || return 1
  ip=$(dhcp_client); [ -n "$ip" ] || { falla "the simulated client got no lease"; return 1; }
  arrendado() { rest "$u" GET ip/dhcp-server/lease | jq -e --arg m "$CLIENT_MAC" '[.[]["mac-address"] | ascii_downcase] | index($m) != null'; }
  esperar 30 arrendado && pasa "ip/dhcp-server/lease: the simulated client's lease ($ip, $CLIENT_MAC)" || falla "the lease is not listed" || return 1
  # CHR has no radios: the Wi-Fi tables are empty or absent; their content needs recordings or a device
  echo "  · $TARGET: note: CHR has no radios; the Wi-Fi tables need recordings or a device"
  # read only: creating an address is refused
  curl -sS --max-time 20 -u "$u" -X PUT "http://127.0.0.1:$P_API/rest/ip/address" -H 'Content-Type: application/json' \
    -d '{"address":"192.0.2.1/24","interface":"ether2"}' | grep -q 'not enough permissions' &&
    pasa "read only: PUT ip/address is refused (not enough permissions)" || falla "the read-only user's write was not refused for permissions" || return 1
  rest "$LAB_RO_USER:wrong" GET system/resource >/dev/null 2>&1 && { falla "a wrong password was accepted"; return 1; } || pasa "a wrong password is refused"
}
