# Cisco

*Español: [es/devices/cisco.md](../es/devices/cisco.md)*

Tonatiuh reads Cisco switches and the Catalyst 9800 embedded wireless controller with a **read-only** user. It never changes their configuration while reading.

## IOS switches

Catalyst switches with IOS or IOS XE (Catalyst, WS-C, C9200, C9300, IE). They are read by the **cisco-ios** connector over SNMPv3.

**Verified:** not yet on a real switch or on Cisco's software. Nothing here claims more than that.

### Create the read-only user

1. Create an SNMPv3 user with authPriv and a read-only view. From the switch's configuration mode, with Tonatiuh at 192.0.2.10 as an example (not yet confirmed):

   ```text
   ip access-list standard TONATIUH-SNMP
    permit host 192.0.2.10
   snmp-server view TONATIUH-RO iso included
   snmp-server group TONATIUH-RO v3 priv read TONATIUH-RO access TONATIUH-SNMP
   snmp-server user tonatiuh-ro TONATIUH-RO v3 auth sha <a long random password> priv aes 128 <another long random password>
   ```

   The group has a `read` view and no `write` view, so the user can only read. The access list lets only Tonatiuh's address use it. Use SHA for authentication and AES 128 for privacy, with passwords of at least 8 characters: that is what the cisco-ios connector speaks.
2. Only if the switch has no v3: v2c with a read-only community (it travels in clear text). The cisco-ios connector speaks only SNMPv3, so a v2c switch is added as a generic SNMP switch (see [Small Business](#small-business)), and you lose what only the Cisco connector reads (CDP neighbours and backups).
3. In «Add device», fill in its address and the read-only user, then press «Test».

Configuration backups are a write-side task: the executor asks the switch to copy its configuration to a single-use TFTP, with its own separate user. The read-only user above cannot do it.

### What you see

- System: uptime, temperature and CPU
- Each port: link, speed, traffic and errors
- Which MAC is behind which port, VLANs and CDP neighbours
- PoE per port, if the switch has it
- Configuration backups, on request

### What you don't see

- The saved configuration is only seen in backups
- Which client is on Wi-Fi and its signal: a switch does not know

## Small Business

Cisco Small Business and CBS switches (SG, CBS). They are read by the generic **snmp** connector, with standard MIBs (IF-MIB, BRIDGE and Q-BRIDGE, LLDP, POWER-ETHERNET, ENTITY-SENSOR).

**Verified:** not yet on a real Cisco switch. The generic SNMP reading was checked in the lab against net-snmp with seeded switch tables, not Cisco's firmware.

### Create the read-only user

1. Turn on SNMP v3 with a read-only user (authPriv). On most models the web page has an **SNMP** menu: create a view that includes everything, a group with that view as **Read** only (no Write, no Notify) and security level **Authentication and Privacy**, then a user `tonatiuh-ro` in that group (menu path not yet confirmed against a specific firmware). If SNMP is off, turn it on in the services settings (often **Security → TCP/UDP Services**) (menu path not yet confirmed against a specific firmware).
2. Only if the switch has no v3: v2c with a read-only community (it travels in clear text). Use a long random community, never `public`.
3. Allow it only from Tonatiuh's address (the management access list, or the community's or user's allowed host, depending on the model) (not yet confirmed).
4. In «Add device», fill in its address and the read-only user, then press «Test».

Tonatiuh tries SHA-1 and SHA-256 for authentication and keeps whichever the switch accepts; privacy is AES 128. Both passwords need at least 8 characters. Up to 8 SNMP switches can be added.

### What you see

- System: name, model, uptime and temperature if it publishes it
- Each port: link, speed, traffic and errors
- Which MAC is behind which port, and LLDP neighbours
- PoE per port, if the switch has it

### What you don't see

- Which client is on Wi-Fi and its signal: a switch does not know
- What each model leaves out of its MIBs (some publish no PoE, temperature or LLDP)
- PoE power per port: the standard MIB has only its state and class
- With v2c, the community travels in clear text, and Tonatiuh says so on the switch

## EWC

The Catalyst 9800 embedded wireless controller (C9800, EWC, C91xxAXI access points running the controller). It is read by the **cisco-ewc** connector over RESTCONF, with the controller's certificate pinned by its fingerprint.

**Verified:** not yet on a real controller or on Cisco's software.

### Create the read-only user

1. Create a read-only user (privilege 1) for RESTCONF (not yet confirmed):

   ```text
   username tonatiuh-ro privilege 1 secret <a long random password>
   restconf
   ```

   Never raise this user to privilege 15. Some IOS XE versions only let privilege 15 use RESTCONF unless NACM grants a lower user read access; if «Test» says access is refused, give `tonatiuh-ro` a NACM read rule instead (not yet confirmed).
2. Copy the controller's certificate fingerprint (SHA-256). Your browser shows it in the certificate details of the controller's page, or, from a computer on the same network:

   ```bash
   openssl s_client -connect 192.0.2.3:443 </dev/null 2>/dev/null | openssl x509 -noout -fingerprint -sha256
   ```

3. In «Add device», fill in its address and the read-only user, then press «Test». The RESTCONF address looks like `https://192.0.2.3/restconf/data/`.

### What you see

- Wi-Fi clients: which AP, which band and their signal
- The APs and their neighbours

### What you don't see

- What comes in by cable or through another router

## Report your model

If your model works (or doesn't), tell us with the **Device report** form on GitHub ([.github/ISSUE_TEMPLATE/device_report.yml](../../.github/ISSUE_TEMPLATE/device_report.yml)). Say the brand, model and firmware version, and what Tonatiuh showed. Never paste IP addresses, MAC addresses, serial numbers or passwords.
