# A managed switch

*Español: [../es/tutorials/managed-switch.md](../es/tutorials/managed-switch.md)*

A managed (or "smart") switch knows what no other device does: which port each device is plugged into, how much traffic goes through each port, errors, and PoE. Most are read over **SNMP**.

## 1. Find your switch's guide

| Your switch | Guide |
|---|---|
| Cisco Catalyst with IOS | [IOS switches](../devices/cisco.md#ios-switches) |
| Cisco Small Business, CBS | [Small Business](../devices/cisco.md#small-business) |
| TP-Link JetStream, Omada (standalone) | [JetStream](../devices/tp-link.md#jetstream) |
| Netgear smart and managed | [Managed switches](../devices/netgear.md#managed-switches) |
| Ubiquiti EdgeSwitch and standalone | [SNMP](../devices/ubiquiti.md#snmp) |
| D-Link DGS | [D-Link](../devices/other.md#d-link) |
| Zyxel GS, XGS | [Zyxel](../devices/other.md#zyxel) |
| HPE Aruba | [HPE Aruba](../devices/other.md#hpe-aruba) |
| TP-Link Easy Smart, Netgear Plus | [Easy Smart](../devices/tp-link.md#easy-smart), [Plus](../devices/netgear.md#plus): discovery only |

## 2. Create the read-only SNMP user

Do it on the switch, following your guide. In short ([the common setup](../devices/other.md#snmp-switches-the-common-setup)):

1. Turn on SNMP v3 with a read-only user, for example `tonatiuh-ro`, security level authPriv (SHA or SHA-256, and AES).
2. Only if the switch has no v3: v2c with a read-only community. It travels in clear text.
3. Allow SNMP only from Tonatiuh's address.

## 3. Add it in Tonatiuh

1. In «Add device», search for your switch's brand or model and pick it.
2. Press **Set up the connection**. Fill in the switch's address (for example `192.0.2.2`), the version (v3 or v2c) and the user's name and passwords (or the community).
3. Press **«Test connection»**. If it fails with v3, check that authentication and privacy match what you set on the switch.
4. Save.

![The Switch screen with each port's link, speed and traffic](../img/tutorials/en/managed-switch-ports.png)

Within a minute the **Switch** screen shows each port: link, speed, traffic and errors, and which device is behind it. If the switch has PoE, the **Power** screen shows each port's PoE state. What a model leaves out (some publish no PoE, temperature or LLDP) is said on its page, never shown as zero.

A switch does not know who is on Wi-Fi: for that, see [access points or a Wi-Fi controller](aps-or-controller.md).

Next: [access points or a Wi-Fi controller](aps-or-controller.md).
