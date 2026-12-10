# The vendor lab

Real vendor systems, run on a maintainer's laptop, for the read-only connectors of 0.4. This lab is what the connector
docs call level 2, **Verified on the vendor's software**: the vendor's own system answers in a VM, but without its
hardware. Nothing here is a simulator, except the SNMP switch's tables, which are seeded data served by a real net-snmp
agent.

```bash
release/lab/lab.sh openwrt            # bring it up, run its smoke test, tear it down
```

```bash
KEEP=1 release/lab/lab.sh routeros    # the same, but leave it running (for a connector under development)
```

```bash
release/lab/lab.sh routeros down      # tear it down (also deletes the run's credentials)
```

Run one target at a time. While a target runs, `~/.cache/tonatiuh-producto/lab/run/<target>/run.env` holds:

- its forwarded API port, `P_API` on 127.0.0.1;
- its per-run credentials.

A connector under test can point at it.

It needs:

- Linux x86-64 with KVM, and `qemu-system-x86_64`;
- `genisoimage`, `debugfs` and `sfdisk`;
- `gpg`, `openssl`, `jq`, `unzip`, `bunzip2` and Python 3;
- the matrix's cached Debian images (`release/matrix/fetch.sh debian13-amd64 debian12-amd64`).

## Targets

| Target | Vendor system | Read API | What the smoke test proves |
|---|---|---|---|
| `openwrt` | OpenWrt 25.12.6 x86-64, official image | ubus over HTTP (`/ubus`, rpcd) | a read-only rpcd user logs in; `system board`, `network.interface dump` and `uci get` answer; the simulated client's DHCP lease is in `luci-rpc getDHCPLeases`; `iwinfo devices` answers (no radios); `uci set` gets "Access denied" |
| `routeros` | MikroTik RouterOS 7.25.3 CHR, official image | REST (`/rest`) | a user in a `read,api,rest-api` group; `system/resource` and `interface` answer; the simulated client's lease is in `ip/dhcp-server/lease`; a write gets "not enough permissions"; a wrong password is refused |
| `opnsense` | OPNsense 26.7, official nano image | REST with an API key | an API key whose user has only "Status: Interfaces" and the Dnsmasq privilege; the interface overview answers; the simulated client's lease is in `dnsmasq/leases/search`; firewall writes and system information get 403; a wrong secret gets 401 |
| `unifi` | UniFi Network Application 10.6.109, Ubiquiti's Debian package | the controller's API | a local admin with the `readonly` role logs in; `stat/sysinfo`, `stat/health` and `stat/sta` answer; creating a network gets `NoPermission`; a wrong password is refused |
| `omada` | Omada Network Application 6.3.0.112, TP-Link's Debian package | Omada Open API | an Open API client (client credentials) with the built-in Viewer role gets a token; sites and clients answer; creating a site gets -1007 (no permission); a wrong secret is refused |
| `snmp` | net-snmp `snmpd` (Debian's package) with seeded switch tables | SNMP v2c and v3 authPriv | IF-MIB (with 64-bit counters), BRIDGE and Q-BRIDGE FDB, LLDP, POWER-ETHERNET and ENTITY-SENSOR answer over v2c, and system and IF-MIB over v3 (SHA-256, AES); a wrong community or key gets nothing; `snmpset` is refused |

### Resources, measured

Memory is the resident size of each VM during the smoke test. Disk is the run folder, deleted by `down`, plus the
cached download, which is kept.

| Target | Vendor VM | Lab host | Run folder | Download |
|---|---|---|---|---|
| `openwrt` | 0.15 GB | 0.9 GB (Debian 13) | 0.5 GB | 14 MB |
| `routeros` | 0.17 GB | 0.9 GB (Debian 13) | 0.5 GB | 45 MB |
| `opnsense` | 1.05 GB | 0.9 GB (Debian 13) | 0.4 GB | 0.5 GB, plus 3.2 GB unpacked once |
| `unifi` | none | 2.8 GB (Debian 12) | 1.5 GB | 148 MB |
| `omada` | none | 3.2 GB (Debian 12) | 1.7 GB | 322 MB |
| `snmp` | none | 0.9 GB (Debian 13) | 0.5 GB | none |

### What each vendor does not let a reader do

These limits are each vendor's, and the connector guides repeat them:

- **OPNsense** has no privilege for DHCP leases alone. The Dnsmasq privilege covers the leases and also Dnsmasq's
  settings, so a key that can read leases can also change Dnsmasq. Everything else is refused.
- **Omada**'s built-in Viewer role keeps one write: its own statistics display (`statics`).
- **Wi-Fi in a VM:** neither OpenWrt nor CHR has radios there, so Wi-Fi clients (`iwinfo assoclist`, the RouterOS
  Wi-Fi tables) cannot be shown.
- **UniFi and Omada** have no devices to adopt, so access points, switches and their clients cannot be shown.

Those parts are tested against recorded responses (level 3) or a real device (level 1).

## The network

```text
  vendor system ── labnet ── lab host: bridge "simlan" (10.66.0.0/24)
   LAN 10.66.0.2   (QEMU dgram     ├─ simulated modem, TP-Link and phone (release/matrix/simulated-lan.sh)
                    on loopback)   └─ DHCP client namespace, MAC 00:00:5E:00:53:20
   mgmt port ── QEMU user mode, restrict=on ── 127.0.0.1:P_API on the laptop
```

- **labnet** is a point-to-point QEMU datagram link on the laptop's loopback. It is not bridged to anything, so the vendor
  system's DHCP server only ever reaches the lab host.
- Every VM's other port is QEMU user networking with `restrict=on`: no route out, and only the forwarded ports on
  127.0.0.1.
- UniFi and Omada run on the lab host itself, and their port is forwarded the same way.
- The lab host is the only VM that reaches the internet, for its packages. It does so only through
  `release/matrix/proxy.py`, which allows public addresses only. Nothing reaches the home LAN.

## Downloads and signatures

`fetch.sh <name>` downloads the vendor software listed in `pins.txt` into `~/.cache/tonatiuh-producto/lab`, only from the
vendor's own host. It checks every download, and every cached file on every use, against the pinned SHA-256:

- **Official sums.** For OpenWrt, MikroTik, OPNsense and Ubiquiti, the pinned sum is the vendor's own published checksum.
- **Signatures.** Where the vendor signs its checksum file (`signatures.txt`), a download must also come with a valid
  signature by the pinned key, over a checksum file that lists the pinned sum:
  - OpenWrt: GPG, OpenWrt Build System key 8A8B…E911;
  - OPNsense: its release's RSA key, pinned by SHA-256.
- **First-download pin.** TP-Link publishes no checksum for Omada, so its first download was pinned (`tofu`), and every
  later download must match that pin.

UniFi and Omada are installed from the vendors' own Debian packages, never from a third-party container image. Their
dependencies come from signed apt repositories whose keys are pinned by fingerprint:

- MongoDB 8.0, from MongoDB's own repository (key 4B07…CA05); both packages accept MongoDB up to 8.0;
- Temurin 25, for UniFi, from Adoptium (key 3B04…F04B); it is the Java UniFi's package names first;
- OpenJDK 17 and jsvc, for Omada, from Debian.

## Licences

Everything here is used only on the maintainer's laptop, for testing. Nothing is redistributed, committed, put in an
image or published.

| Software | Licence |
|---|---|
| OpenWrt | free software, mostly GPL-2.0 |
| RouterOS CHR | MikroTik's licence. The free CHR licence (1 Mbit/s per interface) is enough for these tests. |
| OPNsense | BSD 2-Clause |
| UniFi Network Application | Ubiquiti's proprietary software, free to download, under Ubiquiti's terms |
| Omada Network Application | TP-Link's proprietary software, free to download, under TP-Link's terms |
| MongoDB server | Server Side Public License; run locally, unmodified |
| Temurin and OpenJDK | GPL-2.0 with the Classpath Exception |
| net-snmp | BSD-style |

## Credentials

Each run generates its passwords, API keys, SNMP community and SNMPv3 keys in its own run folder (mode 700). The
vendors' own first-run secrets live there too: the OPNsense API secret and the Omada client secret. `down` deletes them
all with the run. None of them is ever committed, and the vendors' well-known defaults are replaced on first boot:
OPNsense's root password and RouterOS's empty admin password. UniFi and Omada get their first admin from the run.

## Tests

`release/lab/lab_test.sh` runs without downloading or starting anything. It checks:

- the pins and `fetch.sh`, including the vendor-signature checks;
- that every target defines its steps and resources;
- the SNMP seed and its responder;
- that the repository holds no credentials.

It runs in `release/ci/release.sh`.
