# Other devices

*Español: [../es/devices/other.md](../es/devices/other.md)*

Switches read over SNMP, modems with UPnP, devices that send syslog, cloud-only mesh Wi-Fi, and everything else on your network.

## SNMP switches: the common setup

D-Link, Zyxel and HPE Aruba switches are read with the **snmp** connector. It reads standard tables: ports (IF-MIB), which MAC is behind which port (BRIDGE and Q-BRIDGE), neighbours (LLDP), PoE (POWER-ETHERNET) and sensors (ENTITY-SENSOR). It never writes. Up to 8 SNMP devices.

**Create the read-only access.** Menu names change between models; look for **SNMP** in the switch's web page (menu path not yet confirmed against a specific firmware).

1. Turn on **SNMP v3** and create a user, for example `tonatiuh-ro`, with security level **authPriv**:
   - authentication **SHA** or **SHA-256** (Tonatiuh tries both and keeps the one that answers), with `<a long random password>`;
   - privacy **AES** (or **DES** only if the switch offers no AES; then set **des** for it in «Add device»), with another `<a long random password>`;
   - access **read-only** (a read view, no write view).
2. Only if the switch has no v3: use **v2c** with a read-only community (`<a long random community>`, never `public`). It travels in clear text, and Tonatiuh marks that switch with that warning.
3. Allow SNMP only from Tonatiuh's address (often called trusted hosts or an access list) (menu path not yet confirmed against a specific firmware).
4. In «Add device», fill in its address and the read-only user, then press «Test connection».

Its data shows on the **Switch** and **Power** screens, like any other switch.

**Lab finding.** SNMP was proven against net-snmp's `snmpd` with seeded switch tables, not a vendor's switch: all those tables answered over v2c, and system and port tables over v3 (SHA-256, AES); a wrong community or key got nothing, and writes (`snmpset`) were refused. So the setup above is checked, but no D-Link, Zyxel or Aruba model is verified yet.

| What you see | What you don't |
|---|---|
| System: name, model, uptime and temperature if it publishes it | Which client is on Wi-Fi and its signal: a switch does not know |
| Each port: link, speed, traffic and errors | What each model leaves out of its MIBs (some publish no PoE, temperature or LLDP) |
| Which MAC is behind which port, and LLDP neighbours | PoE power per port: only its state and class |
| PoE per port, if the switch has it | |

## D-Link

D-Link **DGS** smart and managed switches (DGS-…), with the **snmp** connector. Follow [the common setup](#snmp-switches-the-common-setup). Some smart models offer only v2c (not yet confirmed); then use a read-only community and limit it to Tonatiuh's address.

**Verified:** not yet.

## Zyxel

Zyxel **GS and XGS** smart and managed switches (GS1…, GS2…, XGS…, XS…), with the **snmp** connector. Follow [the common setup](#snmp-switches-the-common-setup).

**Verified:** not yet.

## HPE Aruba

**Aruba Instant On, ProCurve and CX** switches, with the **snmp** connector. Follow [the common setup](#snmp-switches-the-common-setup). If your switch is managed only from a cloud app and its local page has no SNMP settings, Tonatiuh can only see it through discovery ([Anything else](#anything-else)) (not yet confirmed).

**Verified:** not yet.

## UPnP

Modems and routers with **UPnP IGD** (Internet Gateway Device), with the **upnp** connector. It reads the WAN's state and total traffic, every minute at most.

**Verified:** on hardware, a home modem, with Tonatiuh 0.2.

UPnP's status questions need no user, so there is no read-only user to create.

1. Make sure UPnP is on in the modem.
2. In «Add device», fill in the modem's address (for example `192.0.2.1`), then press «Test connection».

UPnP also lets programs on your network open ports on the modem. Tonatiuh never asks for that, it only reads. If you prefer UPnP off, Tonatiuh cannot read the modem this way.

| What you see | What you don't |
|---|---|
| WAN state and traffic | Connected devices: UPnP does not list them |
| | Each device's usage: only the modem's total |

## Syslog

Any device that can send its log over **syslog (UDP)**, received by the **syslog** connector. Nothing connects to the device: it sends, Tonatiuh listens.

**Verified:** not yet.

1. Make sure the device is in Tonatiuh's inventory (approved). What devices not in the inventory send is dropped.
2. In the device's settings, point its syslog at Tonatiuh's address, UDP port **5514** (the installer's default; it changes if you installed with `--syslog-port`).
3. In Tonatiuh, its «Add device» entry offers **«Go to its device»**: open the device under **Devices** and mark it **«Sends syslog»**.

| What you see | What you don't |
|---|---|
| Their log messages, as they arrive | What they do not send |

## Cloud mesh

**Amazon eero** and **Google Wifi / Nest Wifi**. These systems are managed only from their cloud app: they have no local interface Tonatiuh can read. They are seen by **discovery only**, like [anything else](#anything-else).

**Verified:** not yet.

Nothing to set up: connect it to your network and Tonatiuh finds it.

| What you see | What you don't |
|---|---|
| It shows up in "On your network": address, MAC, maker and its name if it announces one | Its clients, ports and traffic: it only has a cloud app, no local interface Tonatiuh can read |
| Whether it answers, and since when | |

## Anything else

Every device on your network, even with no integration at all, is seen by **discovery**: it listens and asks with ARP, mDNS, SSDP and WS-Discovery. What it finds shows up under **Devices → On your network** and goes to **Pending**; it joins the inventory only when you approve it.

**Verified:** on hardware, a home network (ARP, mDNS, SSDP and WS-Discovery), with Tonatiuh 0.2.

Discovery only scans the subnet of the server's default route, up to 1024 addresses. It does not see other subnets or VLANs, nor devices that neither answer ARP nor announce themselves.

1. Nothing to set up: connect it to your network and Tonatiuh finds it.
2. If your model is not listed in «Add device», send a «Device report» (below).

| What you see | What you don't |
|---|---|
| It shows up in "On your network": address, MAC, maker and its name if it announces one | Its ports, clients and traffic: without a connector Tonatiuh only sees what the network shows |
| Whether it answers, and since when | |

## Report your model

If your device works (or doesn't), or it is not listed, tell us with the **Device report** form on GitHub ([.github/ISSUE_TEMPLATE/device_report.yml](../../.github/ISSUE_TEMPLATE/device_report.yml)). Say the brand, model and firmware version and what Tonatiuh showed. **Never paste IP addresses, MACs, serial numbers, passwords or SNMP communities.**
