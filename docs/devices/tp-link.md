# TP-Link

*Español: [es/devices/tp-link.md](../es/devices/tp-link.md)*

TP-Link makes several families that Tonatiuh treats very differently: some it reads and some it can only see on the network. Tapo cameras have their own guide in [cameras.md](cameras.md#tapo).

## Archer

Archer routers, read by the **tplink** connector through the router's own web page. Only the Archer AXE75 (AXE5400) page is known.

**Verified:** not yet.

### Set it up

The router has no read-only user, so the least-privilege option is the admin password, used only to read. Tonatiuh never changes a setting through it; it keeps the password encrypted in its store.

1. Have the router's web password at hand.
2. In «Add device», fill in its address and the admin password, then press «Test connection». The password is used only to read. Leave the user empty to use `admin`; the address looks like `http://192.0.2.7`.

The router allows one admin session at a time. If you are signed in to its web page when Tonatiuh's turn comes, Tonatiuh skips that round and does not sign you out. It reads every 15 minutes.

### What you see

- Connected clients, by band, with their name and address
- The router's WAN and its traffic

### What you don't see

- Other Archer models: only the AXE75's web page is known
- It has no read-only user: the admin password is used, and only to read
- Each client's signal (this firmware does not report it)
- What happens between one reading and the next

## JetStream

JetStream and Omada switches used standalone (T…G, TL-SG2, TL-SG3, TL-SX, SG2, SG3). They are read by the generic **snmp** connector, with standard MIBs (IF-MIB, BRIDGE and Q-BRIDGE, LLDP, POWER-ETHERNET, ENTITY-SENSOR).

**Verified:** not yet on a real TP-Link switch. The generic SNMP reading was checked in the lab against net-snmp with seeded switch tables, not TP-Link's firmware.

### Create the read-only user

1. Turn on SNMP v3 with a read-only user (authPriv). In the web page, turn SNMP on and create a view that includes everything (**SNMP View Config**) in **MAINTENANCE → SNMP → Global Config**; then a group in **MAINTENANCE → SNMP → SNMP v3 → SNMP Group** with that view as **Read View**, no Write View and security level **AuthPriv**; then a user `tonatiuh-ro` in that group in **SNMP v3 → SNMP User** (per TP-Link docs for the «Configuring SNMP & RMON» guide, T1500G to T2600G models). That guide lists only DES for privacy: on those models, create the v3 user with DES.
2. Only if the switch has no v3: v2c with a read-only community (it travels in clear text). Use a long random community, never `public`.
3. Allow it only from Tonatiuh's address: in **SECURITY → Access Security → Access Control**, choose **IP-based** and add Tonatiuh's address with mask 255.255.255.255 and access interface **SNMP** (per TP-Link docs for the «Configuring Access Security» guide, T1500G to T2600G models). Only the addresses you add can then reach the switch, so also add your own computer for **HTTP**/**HTTPS** before turning it on.
4. In «Add device», fill in its address and the read-only user, then press «Test connection». If the switch's v3 user uses DES, set its v3 privacy to **des** there.

Tonatiuh tries SHA-1 and SHA-256 for authentication and keeps whichever the switch accepts. Privacy is AES 128 unless you set **des** for that switch; Tonatiuh never falls back to DES on its own. DES is weak, but still better than v2c's clear text, and Tonatiuh says so on that device. Both passwords need at least 8 characters. Up to 8 SNMP switches can be added.

### What you see

- System: name, model, uptime and temperature if it publishes it
- Each port: link, speed, traffic and errors
- Which MAC is behind which port, and LLDP neighbours
- PoE per port, if the switch has it

### What you don't see

- Which client is on Wi-Fi and its signal: a switch does not know
- What each model leaves out of its MIBs (some publish no PoE, temperature or LLDP)
- Adopted by an Omada controller: read it through the controller (see [Omada](#omada))
- PoE power per port: the standard MIB has only its state and class

## Omada

The Omada controller: the software controller, an OC hardware controller or a gateway with the controller built in. It is read by the **omada** connector through the controller's Open API, with client credentials.

**Verified:** on the vendor's software, for what the lab has: Omada Network Application 6.3.0.112 (in a VM), Tonatiuh 0.4. The connector read it over https with the fingerprint pinned, with an Open API client in the built-in Viewer role: the token and the site. Nothing was adopted there, so clients and devices are not verified yet, nor on real hardware.

### Create the read-only access

1. In the controller, create an Open API credential with client credentials and the Viewer role. In **Global View**, go to **Settings → Platform Integration → Open API** and click **Add New Credential**: mode **Client**, role **Viewer**, and in **Site Privileges** only the sites you want Tonatiuh to read (per TP-Link docs for Omada Controller 6.4 and later).
2. Write down the **Client Secret** right away: it is shown once, in the pop-up after the credential is created, and cannot be seen again. Then click **View** under **Action** for the credential to see the **Client ID** and the controller's **Omada ID** (per TP-Link docs for Omada Controller 6.4 and later). Keep the secret like a password.
3. In «Add device», fill in its address (for example `https://192.0.2.10:8043`), the Omada ID, the Client ID and the Client Secret, leave the fingerprint empty and press «Test connection».
4. The first «Test connection» reads nothing: it shows the fingerprint (SHA-256) of the certificate the controller presented. Check it against the controller's certificate in your browser, paste it in the fingerprint field and press «Test connection» again. From then on Tonatiuh only talks to a controller with that certificate; if the certificate changes, reading stops until you pin the new one.

These steps follow TP-Link's docs for Omada Controller 6.4 and later; the lab ran Omada Network Application 6.3.0.112, so menu names may differ slightly on older versions.

### What you will see

- Clients, with their AP or port and signal
- APs, switches and gateways the controller manages

### What you won't see

- The Viewer role still keeps one write: «statics», its own statistics view
- Wi-Fi clients and radios: not verified on the vendor's software yet (nothing was adopted in the lab: a controller only knows the clients of the APs it manages)

### What the lab found

On Omada Network Application 6.3.0.112, in a VM: an Open API client with the built-in Viewer role got a token, and the site and client lists answered; creating a site was refused (no permission); a wrong secret was refused. The lab had no devices to adopt, so access points, switches and their clients could not be shown. TP-Link's Viewer role keeps one write, its own statistics display (`statics`); there is no narrower built-in role.

## Easy Smart

Easy Smart switches (TL-SG1…E, TL-SG1…PE). Tonatiuh only sees them through **discovery**.

They have no SNMP, and their configuration utility is not an interface Tonatiuh can read, so there is no read-only way in.

### Set it up

1. Nothing to set up: connect it to your network and Tonatiuh finds it.

### What you see

- It shows up in «On your network»: address, MAC, maker and its name if it announces one
- Whether it answers, and since when

### What you don't see

- Its ports and traffic: it has no SNMP and its utility is not an interface Tonatiuh can read
- Discovery only looks at the subnet of the default route (up to 1024 addresses)

## Deco

Deco mesh units. Tonatiuh only sees them through **discovery**.

Deco is managed only from TP-Link's cloud app; it has no local interface Tonatiuh can read.

### Set it up

1. Nothing to set up: connect it to your network and Tonatiuh finds it.

### What you see

- It shows up in «On your network»: address, MAC, maker and its name if it announces one
- Whether it answers, and since when

### What you don't see

- Its clients, ports and traffic: it only has a cloud app, no local interface Tonatiuh can read

## Report your model

If your model works (or doesn't), tell us with the **Device report** form on GitHub ([.github/ISSUE_TEMPLATE/device_report.yml](../../.github/ISSUE_TEMPLATE/device_report.yml)). Say the brand, model and firmware version, and what Tonatiuh showed. Never paste IP addresses, MAC addresses, serial numbers or passwords.
