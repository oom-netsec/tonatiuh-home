# Netgear

*Español: [es/devices/netgear.md](../es/devices/netgear.md)*

Netgear has switches Tonatiuh reads over SNMP, Plus switches it can only see on the network, and Nighthawk and Orbi routers it reads with their own connector.

## Managed switches

Smart and managed switches (GS1…T…, GS3…T…, GS5…T…, GS7…T…, GSM…, GC…, M4…, MS5…, XS7…T…). They are read by the generic **snmp** connector, with standard MIBs (IF-MIB, BRIDGE and Q-BRIDGE, LLDP, POWER-ETHERNET, ENTITY-SENSOR).

**Verified:** not yet on a real Netgear switch. The generic SNMP reading was checked in the lab against net-snmp with seeded switch tables, not Netgear's firmware.

### Create the read-only user

1. Turn on SNMP v3 with a read-only user (authPriv). The SNMP settings are usually under **System → SNMP** in the web page (menu path not yet confirmed against a specific firmware). Pick authentication SHA and privacy AES if the switch offers them. On some models SNMPv3 is tied to an existing account instead of a separate user: then use the switch's read-only (guest) account if it has one, never the admin account (not yet confirmed).
2. Only if the switch has no v3, or v3 only works with the admin account: v2c with a read-only community (it travels in clear text). Use a long random community, never `public`.
3. Allow it only from Tonatiuh's address (the community's allowed host or the management access list) (menu path not yet confirmed against a specific firmware).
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
- PoE power per port: the standard MIB has only its state and class

<a id="plus"></a>
## Plus switches

Plus switches (GS1…E, GS3…E, GS1…EP, GS3…EP, GS3…EPP, GS1…PE, GS1…EMX, JGS5…E, JGS5…PE). Tonatiuh only sees them through **discovery**.

Plus switches have no SNMP, and Netgear's configuration utility is not an interface Tonatiuh can read, so there is no read-only way in.

### Set it up

1. Nothing to set up: connect it to your network and Tonatiuh finds it.

### What you see

- It shows up in «On your network»: address, MAC, maker and its name if it announces one
- Whether it answers, and since when

### What you don't see

- Its ports and traffic: Plus switches have no SNMP
- Discovery only looks at the subnet of the default route (up to 1024 addresses)

<a id="nighthawk-orbi"></a>
## Nighthawk and Orbi routers

Nighthawk and Orbi routers (R6…, R7…, R8…, RAX…, RBR…, RBK…, RBE…). They are read by the **netgear** connector through the routers' SOAP interface.

**Status:** the netgear connector is available in «Add device». It was built from the public specification only, with no recorded responses, so it is not verified yet.

### Set it up

These routers have no read-only user, so the least-privilege option is the admin password, used only to read. Tonatiuh never changes a setting through it, and keeps it encrypted in its store.

> **Over http, the router's admin password travels unencrypted.** The SOAP interface sends the username and password in every login. On `http://` (port 5000 or 80), anyone who can watch your home network can read the full admin password of your router, at every login. Use https when your router offers it; Tonatiuh says so on the device when it reads over http.

1. Have the router's admin password at hand.
2. If the router has https, use it and pin its fingerprint: over http the password travels unencrypted. Then write its address with https and the port of its https page (your router's manual says which), for example `https://192.0.2.1:<port>`. Only if your router has no https, use `http://192.0.2.1:5000`, knowing the password crosses the network unencrypted.
3. In «Add device», fill in its address and the admin password, then press «Test connection». Over https, the first «Test connection» reads nothing and shows the fingerprint (SHA-256) of the router's certificate: check it, paste it in the fingerprint field and press «Test connection» again. From then on Tonatiuh only talks to a router with that certificate. The password is used only to read.

### What you will see

- Connected devices, with their name and address
- Its model and firmware version

### What you won't see

- Which models and firmware answer: it changes with each one
- It has no read-only user: the admin password is used, and only to read
- Over http its login sends the admin password unencrypted: use https where the router has it
- Internet traffic: not read

## Report your model

If your model works (or doesn't), tell us with the **Device report** form on GitHub ([.github/ISSUE_TEMPLATE/device_report.yml](../../.github/ISSUE_TEMPLATE/device_report.yml)). Say the brand, model and firmware version, and what Tonatiuh showed. Never paste IP addresses, MAC addresses, serial numbers or passwords.
