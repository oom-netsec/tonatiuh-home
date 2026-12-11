# Cisco

*Español: [es/devices/cisco.md](../es/devices/cisco.md)*

Tonatiuh reads Cisco switches and the Catalyst 9800 embedded wireless controller with a **read-only** user. It never changes their configuration while reading.

## IOS switches

Catalyst switches with IOS or IOS XE (Catalyst, WS-C, C1000, C2960, C3560, C3650, C3850, C9200, C9300, C9500, also written without the C, and IE). They are read by the **cisco-ios** connector over SNMPv3.

**Verified:** not yet on a real switch or on Cisco's software. Nothing here claims more than that.

### Create the read-only user

1. Create an SNMPv3 user with authPriv and a read-only view. From the switch's configuration mode, with Tonatiuh at 192.0.2.10 as an example (per Cisco docs for IOS XE 17.15.x on Catalyst 9300 for the group and user, and Cisco's IOS XE SNMP configuration guide for the view):

   ```text
   ip access-list standard TONATIUH-SNMP
    permit host 192.0.2.10
   snmp-server view TONATIUH-RO iso included
   snmp-server group TONATIUH-RO v3 priv read TONATIUH-RO access TONATIUH-SNMP
   snmp-server user tonatiuh-ro TONATIUH-RO v3 auth sha <a long random password> priv aes 128 <another long random password>
   ```

   The group has a `read` view and no `write` view, so the user can only read. The access list lets only Tonatiuh's address use it. Use SHA for authentication and AES 128 for privacy, with passwords of at least 8 characters: that is what the cisco-ios connector speaks.
2. Only if the switch has no v3: v2c with a read-only community (it travels in clear text). The cisco-ios connector speaks only SNMPv3, so a v2c switch is added as a generic SNMP switch (see [Small Business](#small-business)), and you lose what only the Cisco connector reads (CDP neighbours and backups).
3. In «Add device», fill in its address and the read-only user, then press «Test connection».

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

1. Turn on SNMP v3 with a read-only user (authPriv). In the web page: create a view that includes everything in **SNMP → Views**, a group in **SNMP → Groups** with that view as **Read** only (no Write, no Notify) and security level **Authentication and Privacy**, then a user `tonatiuh-ro` in that group in **SNMP → Users** (per Cisco docs for the Cisco Business 350 Series, administration guide updated December 2021). SNMP is off from the factory: turn on **SNMP Service** in **Security → TCP/UDP Services** (per Cisco docs for the Cisco Business 350 Series, administration guide updated December 2021).
2. Only if the switch has no v3: v2c with a read-only community (it travels in clear text). Use a long random community, never `public`.
3. Allow it only from Tonatiuh's address. For v3, use an access profile in **Security → Mgmt Access Method → Access Profiles** with a rule in **Profile Rules** that permits SNMP from Tonatiuh's address; anything an active profile does not match is dropped, so add a rule for your own computer's web access first. For a v2c community, set its **SNMP Management Station** to **User Defined** with Tonatiuh's address (per Cisco docs for the Cisco Business 350 Series, administration guide updated December 2021).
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
- With v2c, the community travels in clear text, and Tonatiuh says so on the switch

## EWC

The Catalyst 9800 embedded wireless controller (C9800, EWC, C91xxAXI access points running the controller). It is read by the **cisco-ewc** connector over RESTCONF, with the controller's certificate pinned by its fingerprint.

**Verified:** not yet on a real controller or on Cisco's software.

### Create the read-only user

1. Create a read-only user (privilege 1) for RESTCONF and give privilege 1 NACM read rules (per Cisco docs for the Catalyst 9800 programmability guide, 17.5 and later, and the IOS XE 26.x programmability guide). The last line is run from privileged EXEC mode, not configuration mode:

   ```text
   username tonatiuh-ro privilege 1 secret <a long random password>
   ip http secure-server
   restconf
   request platform software yang-management nacm populate-read-rules privilege 1
   ```

   Never raise this user to privilege 15. RESTCONF follows NACM, and without NACM rules only privilege 15 can read anything; the read rules give privilege 1 read-only access (get, get-config, get-schema) with secrets masked. Cisco documents this read-only user from release 17.5 (per Cisco docs for the Catalyst 9800 programmability guide, 17.5 and later). Before 17.5, Cisco's guide says NETCONF needed privilege 15, so a read-only user may not work on older releases (not yet confirmed for RESTCONF).
2. Copy the controller's certificate fingerprint (SHA-256). Your browser shows it in the certificate details of the controller's page, or, from a computer on the same network:

   ```bash
   openssl s_client -connect 192.0.2.3:443 </dev/null 2>/dev/null | openssl x509 -noout -fingerprint -sha256
   ```

3. In «Add device», fill in its address and the read-only user, then press «Test connection». The RESTCONF address looks like `https://192.0.2.3/restconf/data/`.

### What you see

- Wi-Fi clients: which AP, which band and their signal
- The APs and their neighbours

### What you don't see

- What comes in by cable or through another router

## Report your model

If your model works (or doesn't), tell us with the **Device report** form on GitHub ([.github/ISSUE_TEMPLATE/device_report.yml](../../.github/ISSUE_TEMPLATE/device_report.yml)). Say the brand, model and firmware version, and what Tonatiuh showed. Never paste IP addresses, MAC addresses, serial numbers or passwords.
