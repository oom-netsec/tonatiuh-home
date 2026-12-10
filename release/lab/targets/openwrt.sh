# OpenWrt x86-64 (the official release image) in a VM: LAN 10.66.0.2 on labnet with its DHCP server, management on the
# restricted user-mode port, and a read-only rpcd user whose ACL only allows reading over ubus (HTTP /ubus, JSON-RPC).
# The image is configured before its first boot: a uci-defaults script and the ACL are written into its ext4 root with debugfs.
# shellcheck shell=bash disable=SC2034,SC2154  # sourced by lab.sh: it sets aqui and reads RAM_MB, DISK_MB, up and smoke
RAM_MB=256        # the VM; plus the lab host (1024)
DISK_MB=400       # the unpacked image (≈ 120 MB) and the lab host's overlay

ubus() { # ubus <session> <object> <method> [json args]: the result's array, or the JSON-RPC error
  curl -fsS --max-time 20 "http://127.0.0.1:$P_API/ubus" -H 'Content-Type: application/json' \
    -d "{\"jsonrpc\":\"2.0\",\"id\":1,\"method\":\"call\",\"params\":[\"$1\",\"$2\",\"$3\",${4:-{\}}]}"
}
login() { ubus 00000000000000000000000000000000 session login "{\"username\":\"$LAB_RO_USER\",\"password\":\"$LAB_RO_PASS\"}" | jq -er '.result[1].ubus_rpc_session'; }

up() {
  local img start size
  img=$("$aqui/fetch.sh" openwrt) || return 1
  gunzip -c "$img" >"$R/openwrt.img" 2>/dev/null; [ -s "$R/openwrt.img" ] || { falla "could not unpack the image"; return 1; }  # gzip warns about OpenWrt's trailing metadata
  read -r start size < <(sfdisk -J "$R/openwrt.img" | jq -r '.partitiontable.partitions[1] | "\(.start) \(.size)"')
  dd if="$R/openwrt.img" of="$R/root.ext4" bs=512 skip="$start" count="$size" status=none
  cat >"$R/99-lab" <<EOF
# the lab's network and read-only user (generated per run)
uci -q delete network.wan; uci -q delete network.wan6
uci batch <<'UCI'
set system.@system[0].hostname='lab-openwrt'
set network.lan.ipaddr='$LAN_VENDOR'
set network.lan.netmask='255.255.255.0'
set network.mgmt=interface
set network.mgmt.device='eth1'
set network.mgmt.proto='dhcp'
add_list firewall.@zone[0].network='mgmt'
set dhcp.lan.start='100'
set dhcp.lan.limit='50'
set rpcd.lab=login
set rpcd.lab.username='$LAB_RO_USER'
set rpcd.lab.password='$(openssl passwd -1 "$LAB_RO_PASS")'
add_list rpcd.lab.read='lab-ro'
commit
UCI
EOF
  cat >"$R/lab-ro.json" <<'EOF'
{
  "lab-ro": {
    "description": "Tonatiuh lab: read only",
    "read": {
      "ubus": {
        "system": ["board", "info"],
        "luci-rpc": ["getDHCPLeases", "getNetworkDevices"],
        "network.interface": ["dump"],
        "iwinfo": ["devices", "info", "assoclist"],
        "uci": ["get", "configs"]
      },
      "uci": ["system", "network", "dhcp", "wireless"]
    }
  }
}
EOF
  printf 'cd /etc/uci-defaults\nwrite %s 99-lab\ncd /usr/share/rpcd/acl.d\nwrite %s lab-ro.json\n' "$R/99-lab" "$R/lab-ro.json" >"$R/debugfs.cmd"
  debugfs -w -f "$R/debugfs.cmd" "$R/root.ext4" >"$R/debugfs.log" 2>&1 || { falla "debugfs could not write into the image"; return 1; }
  dd if="$R/root.ext4" of="$R/openwrt.img" bs=512 seek="$start" conv=notrunc status=none; rm -f "$R/root.ext4"
  labhost_up 1024 || return 1
  # NIC 1 is eth0 (lan, on labnet), NIC 2 is eth1 (mgmt)
  vm openwrt "$RAM_MB" -drive "file=$R/openwrt.img,if=virtio,format=raw" \
    -netdev "$(labnet_vendor)" -device virtio-net-pci,netdev=lan,mac=00:00:5e:00:53:f2 \
    -netdev "$(mgmt 80)" -device virtio-net-pci,netdev=mgmt || return 1
  esperar 300 login || { falla "the read-only user cannot log in over ubus (see $R/openwrt.log)"; return 1; }
  pasa "up: OpenWrt answers ubus on 127.0.0.1:$P_API"
}

smoke() {
  local s ip
  s=$(login) || { falla "login"; return 1; }
  ubus "$s" system board | jq -e '.result[1].release.version' >"$R/version" && pasa "system board: OpenWrt $(tr -d '"' <"$R/version")" || falla "system board" || return 1
  ubus "$s" network.interface dump | jq -e --arg ip "$LAN_VENDOR" '[.result[1].interface[] | select(.interface == "lan") | .["ipv4-address"][].address] | index($ip) != null' >/dev/null &&
    pasa "network.interface dump: lan is $LAN_VENDOR" || falla "network.interface dump" || return 1
  ip=$(dhcp_client); [ -n "$ip" ] || { falla "the simulated client got no lease"; return 1; }
  arrendado() { ubus "$s" luci-rpc getDHCPLeases | jq -e --arg m "$CLIENT_MAC" '[.result[1].dhcp_leases[].macaddr | ascii_downcase] | index($m) != null'; }
  esperar 30 arrendado &&
    pasa "luci-rpc getDHCPLeases: the simulated client's lease ($ip, $CLIENT_MAC)" || falla "the lease is not in getDHCPLeases" || return 1
  ubus "$s" uci get '{"config":"dhcp","section":"lan"}' | jq -e '.result[1].values.start == "100"' >/dev/null &&
    pasa "uci get: the lan DHCP settings" || falla "uci get" || return 1
  # no radios in a VM: iwinfo answers, with nothing to list; assoclist needs real Wi-Fi hardware (recordings or a device)
  ubus "$s" iwinfo devices | jq -e '.result[1].devices == []' >/dev/null && pasa "iwinfo devices answers: none" || falla "iwinfo devices" || return 1
  echo "  · $TARGET: note: no radios in a VM; iwinfo assoclist needs recordings or a device"
  # read only: a write through uci is refused (access denied)
  ubus "$s" uci set '{"config":"system","section":"@system[0]","values":{"hostname":"x"}}' | jq -e '.error.code == -32002' >/dev/null &&
    pasa "read only: uci set is refused" || falla "the read-only user could write" || return 1
}
