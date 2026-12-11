# OPNsense firewalls

*Español: [es/devices/opnsense.md](../es/devices/opnsense.md)*

## OPNsense

OPNsense firewalls. They are read by the **opnsense** connector over OPNsense's REST API, with an API key that belongs to a user with only two privileges.

**Verified:** on the vendor's software: OPNsense 26.7 (nano image, in a VM), Tonatiuh 0.4. The connector read it live in the lab with the key's two privileges below. Not yet on real hardware.

### Create the read-only user

OPNsense has no "read only" switch: its privileges are per page and API path. The least-privilege setup is a user with only the two privileges below.

1. Create a user with only the privileges this guide lists, and an API key for it. In **System → Access → Users**, add a user `tonatiuh-ro`. Tick the option to generate a scrambled password (nobody needs to sign in to the web page with it), and give it no group (menu path not yet confirmed against a specific firmware).
2. In the user's **Privileges**, add only these two:
   - **Status: Interfaces** (`page-status-interfaces`): the interfaces and their state;
   - the **Dnsmasq** DNS/DHCP privilege (`page-services-dnsforwarder`): the DHCP leases.
3. Save, then in the same user, under **API keys**, create a key. OPNsense downloads a small file with the key and its secret; keep it like a password and delete the file once Tonatiuh has them (menu path not yet confirmed against a specific firmware).
4. In «Add device», fill in its address and the read-only user (the key and its secret), then press «Test connection». Over https, with the fingerprint pinned it reads; without it, it reads nothing and «Test connection» shows the certificate fingerprint it saw so you can pin it.

**Know this before you do it:** there is no lease-only privilege. The Dnsmasq one is the only privilege that covers the DHCP leases, and it also lets that key change Dnsmasq's settings. Tonatiuh only reads with it, but whoever holds the key could change Dnsmasq. Everything else is refused to this key.

### What you will see

- DHCP leases (Dnsmasq)
- Interfaces (LAN and WAN) with their state and speed (from «media»)
- The WAN

### What you won't see

- There is no lease-only privilege: the Dnsmasq one also lets that user change Dnsmasq
- Gateways: gateway state is not read with these privileges (OPNsense answers 403; it needs another privilege the connector does not ask for)
- Traffic rates: the interface statistics also answer 403, so rates stay unknown

### What the lab found

On OPNsense 26.7 (the official nano image) in a VM, an API key whose user had only «Status: Interfaces» and the Dnsmasq privilege read the interface overview and the DHCP lease of a simulated client (`dnsmasq/leases/search`). A firewall write and a read of the system information were refused (403), and a wrong secret was refused (401). The lab handed out addresses with Dnsmasq; leases from another DHCP server on OPNsense were not checked.

## Report your model

If your model works (or doesn't), tell us with the **Device report** form on GitHub ([.github/ISSUE_TEMPLATE/device_report.yml](../../.github/ISSUE_TEMPLATE/device_report.yml)). Say the OPNsense version and hardware, and what Tonatiuh showed. Never paste IP addresses, MAC addresses, serial numbers, API keys or passwords.
