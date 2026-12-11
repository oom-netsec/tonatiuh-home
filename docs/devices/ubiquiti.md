# Ubiquiti

*Español: [es/devices/ubiquiti.md](../es/devices/ubiquiti.md)*

Ubiquiti gear is read in one of two ways: through the UniFi Network controller, or, for EdgeSwitch and standalone switches, over SNMP.

## UniFi

UniFi Network, as the self-hosted application or on a UniFi OS console (Cloud Key, Dream Machine, UniFi OS Server). It is read by the **unifi** connector through the controller's local API. Only the self-hosted application has been tried; consoles are read from public descriptions and are not verified yet.

**Verified:** on the vendor's software, for what the lab has: UniFi Network 10.6.109 (the application, in a VM), Tonatiuh 0.4. The connector logged in as the read-only admin over https with the fingerprint pinned and read its role, the default site and the system information. Nothing was adopted there, so clients, APs, switches and their ports are not verified yet, nor on real hardware.

### Create the read-only user

1. Create a local user with the «View Only» role. In UniFi Network, in the admins and users settings, add an admin `tonatiuh-ro`, restrict it to **local access only** (not a Ubiquiti cloud account), give it the **View Only** role, and set `<a long random password>` (menu path not yet confirmed against a specific firmware).
2. If you run several sites, note the name of the site Tonatiuh should read.
3. In «Add device», fill in its address and the read-only user, then press «Test connection». «Test connection» shows the certificate fingerprint it saw so you can pin it; without a pinned fingerprint nothing is read over https.

### What you will see

- Clients, with their AP or switch port
- APs, switches and their ports

### What you won't see

- Nothing was adopted in the lab: clients, APs and switches are not verified on the vendor's software yet
- UniFi OS consoles (Cloud Key, Dream Machine, UniFi OS Server): read at /api/auth/login and /proxy/network, from public descriptions; not verified yet
- Ubiquiti cloud-only setups (no local console)

### What the lab found

On UniFi Network Application 10.6.109 (Ubiquiti's own Debian package) in a VM, a local admin with the read-only role signed in, and the system information, site health and client list answered. Creating a network was refused (`NoPermission`), and a wrong password was refused. The lab had no devices to adopt, so access points, switches and their clients could not be shown.

## SNMP

EdgeSwitch and other standalone Ubiquiti switches (ES-…, EdgeSwitch…, USW-…). They are read by the generic **snmp** connector, with standard MIBs (IF-MIB, BRIDGE and Q-BRIDGE, LLDP, POWER-ETHERNET, ENTITY-SENSOR).

**Verified:** not yet on a real Ubiquiti switch. The generic SNMP reading was checked in the lab against net-snmp with seeded switch tables, not Ubiquiti's firmware.

### Create the read-only user

1. Turn on SNMP v3 with a read-only user (authPriv). On an EdgeSwitch, the SNMP settings are in the web page or the CLI: create a user `tonatiuh-ro` with authentication SHA and encryption AES, in a group or view that can only read (menu path not yet confirmed against a specific firmware).
2. Only if the switch has no v3: v2c with a read-only community (it travels in clear text). Use a long random community, never `public`.
3. Allow it only from Tonatiuh's address.
4. In «Add device», fill in its address and the read-only user, then press «Test connection».

Tonatiuh tries SHA-1 and SHA-256 for authentication and keeps whichever the switch accepts; privacy is AES 128, or DES if you set **des** for a switch that offers no AES (Tonatiuh never falls back to DES on its own). Both passwords need at least 8 characters. Up to 8 SNMP switches can be added.

### What you see

- System: name, model, uptime and temperature if it publishes it
- Each port: link, speed, traffic and errors
- Which MAC is behind which port, and LLDP neighbours
- PoE per port, if the switch has it

### What you don't see

- Which client is on Wi-Fi and its signal: a switch does not know
- What each model leaves out of its MIBs (some publish no PoE, temperature or LLDP)
- Adopted by UniFi: read it through the controller (see [UniFi](#unifi))
- PoE power per port: the standard MIB has only its state and class

## Report your model

If your model works (or doesn't), tell us with the **Device report** form on GitHub ([.github/ISSUE_TEMPLATE/device_report.yml](../../.github/ISSUE_TEMPLATE/device_report.yml)). Say the brand, model and firmware version, and what Tonatiuh showed. Never paste IP addresses, MAC addresses, serial numbers or passwords.
