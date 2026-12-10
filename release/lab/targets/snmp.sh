# net-snmp's snmpd (Debian's package) on the lab host, answering on the simulated LAN as a 10-port PoE switch: its own system
# group, and the seeded tables (snmp/seed.txt: IF-MIB, BRIDGE and Q-BRIDGE FDB, LLDP, POWER-ETHERNET, ENTITY-SENSOR) through
# pass_persist. SNMPv2c with a per-run community and SNMPv3 authPriv (SHA-256, AES) with a per-run user. Queried with
# net-snmp's own tools from a simulated device's namespace, so every request crosses the simulated LAN.
# shellcheck shell=bash disable=SC2034,SC2154  # sourced by lab.sh: it sets aqui and reads RAM_MB, DISK_MB, up and smoke
RAM_MB=0          # no VM of its own: the lab host (1024)
DISK_MB=300       # the lab host's overlay with snmpd

desde() { H "nsenter --net=/run/netns/telefono $*"; }   # from the simulated phone (10.66.0.11)
v2() { desde "snmp$1 -v2c -c '$LAB_SNMP_COMMUNITY' -On -t 3 -r 1 $LAN_HOST ${*:2}"; }
v3() { desde "snmp$1 -v3 -l authPriv -u lab-v3 -a SHA-256 -A '$LAB_SNMP_AUTH' -x AES -X '$LAB_SNMP_PRIV' -On -t 3 -r 1 $LAN_HOST ${*:2}"; }

up() {
  labhost_up 1024 snmpd snmp || return 1
  local d=/usr/local/lib/lab o
  H "mkdir -p $d" && scp -q -i "$R/key" -P "$P_SSH" -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null \
    "$aqui/snmp/passpersist.py" "$aqui/snmp/seed.txt" root@127.0.0.1:$d/ || { falla "copying the seed"; return 1; }
  {
    echo "agentAddress udp:161"
    echo "sysName lab-switch"
    echo "sysDescr Tonatiuh lab switch (net-snmp with seeded tables)"
    echo "rocommunity $LAB_SNMP_COMMUNITY 10.66.0.0/24"
    echo "rouser lab-v3 priv"
    # each seeded subtree through pass_persist; where snmpd has its own module (ifNumber, ifTable, ifXTable) at the very same
    # OID, so that the lower priority number (10 < 127) wins: a shorter OID would lose to the module's longer registration
    for o in .1.3.6.1.2.1.2.1 .1.3.6.1.2.1.2.2 .1.3.6.1.2.1.31.1.1 .1.3.6.1.2.1.17 .1.0.8802.1.1.2 .1.3.6.1.2.1.105 .1.3.6.1.2.1.99 .1.3.6.1.2.1.47; do
      echo "pass_persist -p 10 $o /usr/bin/python3 -I $d/passpersist.py $d/seed.txt $o"
    done
  } >"$R/snmpd.conf"
  scp -q -i "$R/key" -P "$P_SSH" -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null "$R/snmpd.conf" root@127.0.0.1:/etc/snmp/snmpd.conf &&
  H "systemctl stop snmpd && echo 'createUser lab-v3 SHA-256 $LAB_SNMP_AUTH AES $LAB_SNMP_PRIV' >>/var/lib/snmp/snmpd.conf && systemctl start snmpd" ||
    { falla "configuring snmpd"; return 1; }
  esperar 60 v2 get .1.3.6.1.2.1.1.5.0 || { falla "snmpd does not answer"; return 1; }
  pasa "up: snmpd answers on $LAN_HOST:161 (simulated LAN)"
}

smoke() {
  v2 get .1.3.6.1.2.1.1.5.0 | grep -q lab-switch && pasa "v2c system: sysName" || falla "v2c sysName" || return 1
  [ "$(v2 walk .1.3.6.1.2.1.31.1.1.1.1 | grep -c STRING)" = 10 ] && pasa "v2c IF-MIB: 10 ifName" || falla "IF-MIB ifName" || return 1
  v2 walk .1.3.6.1.2.1.31.1.1.1.6 | grep -q Counter64 && pasa "v2c IF-MIB: 64-bit counters" || falla "ifHCInOctets" || return 1
  [ "$(v2 walk .1.3.6.1.2.1.17.4.3.1.2 | grep -c INTEGER)" = 5 ] && pasa "v2c BRIDGE-MIB: 5 FDB entries" || falla "BRIDGE FDB" || return 1
  [ "$(v2 walk .1.3.6.1.2.1.17.7.1.2.2.1.2 | grep -c INTEGER)" = 5 ] && pasa "v2c Q-BRIDGE-MIB: 5 FDB entries on VLAN 1" || falla "Q-BRIDGE FDB" || return 1
  v2 walk .1.0.8802.1.1.2.1.4.1.1.9 | grep -q lab-router && pasa "v2c LLDP-MIB: a neighbour" || falla "LLDP" || return 1
  [ "$(v2 walk .1.3.6.1.2.1.105.1.1.1.6 | grep -c 'INTEGER: 3')" = 2 ] && pasa "v2c POWER-ETHERNET-MIB: 2 ports delivering power" || falla "PoE" || return 1
  v2 get .1.3.6.1.2.1.99.1.1.1.4.1 | grep -q 'INTEGER: 42' && pasa "v2c ENTITY-SENSOR-MIB: 42 °C" || falla "sensor" || return 1
  v3 get .1.3.6.1.2.1.1.5.0 | grep -q lab-switch && [ "$(v3 walk .1.3.6.1.2.1.2.2.1.2 | grep -c STRING)" = 10 ] &&
    pasa "v3 authPriv (SHA-256, AES): system and IF-MIB" || falla "v3 authPriv" || return 1
  desde "snmpget -v3 -l authPriv -u lab-v3 -a SHA-256 -A '$LAB_SNMP_AUTH' -x AES -X wrong-privacy -t 2 -r 0 $LAN_HOST .1.3.6.1.2.1.1.5.0" >/dev/null 2>&1 &&
    { falla "v3 with a wrong privacy key answered"; return 1; } || pasa "v3 with a wrong key gets nothing"
  desde "snmpget -v2c -c wrong-community -t 2 -r 0 $LAN_HOST .1.3.6.1.2.1.1.5.0" >/dev/null 2>&1 &&
    { falla "a wrong community answered"; return 1; } || pasa "a wrong community gets nothing"
  desde "snmpset -v2c -c '$LAB_SNMP_COMMUNITY' -t 2 -r 0 $LAN_HOST .1.3.6.1.2.1.1.5.0 s x" >/dev/null 2>&1 &&
    { falla "a set was accepted"; return 1; } || pasa "read only: snmpset is refused"
}
