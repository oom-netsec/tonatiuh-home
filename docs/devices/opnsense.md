# OPNsense firewalls

*Español: [es/devices/opnsense.md](../es/devices/opnsense.md)*

## OPNsense

OPNsense firewalls. They will be read by the **opnsense** connector over OPNsense's REST API, with an API key that belongs to a user with only two privileges.

**Status:** the opnsense connector is coming in a later update. Nothing is verified yet, and «Add device» shows it as not available. You can prepare the user and its key now.

### Create the read-only user

OPNsense has no "read only" switch: its privileges are per page and API path. The least-privilege setup is a user with only the two privileges below.

1. Create a user with only the privileges this guide lists, and an API key for it. In **System → Access → Users**, add a user `tonatiuh-ro`. Tick the option to generate a scrambled password (nobody needs to sign in to the web page with it), and give it no group (menu path not yet confirmed against a specific firmware).
2. In the user's **Privileges**, add only these two:
   - **Status: Interfaces** (`page-status-interfaces`): the interfaces and their state;
   - the **Dnsmasq** DNS/DHCP privilege (`page-services-dnsforwarder`): the DHCP leases.
3. Save, then in the same user, under **API keys**, create a key. OPNsense downloads a small file with the key and its secret; keep it like a password and delete the file once Tonatiuh has them (menu path not yet confirmed against a specific firmware).
4. When the connector arrives: in «Add device», fill in its address and the read-only user (the key and its secret), then press «Test». «Test» shows the certificate fingerprint it saw so you can pin it; without a pinned fingerprint nothing is read over https.

**Know this before you do it:** there is no lease-only privilege. The Dnsmasq one is the only privilege that covers the DHCP leases, and it also lets that key change Dnsmasq's settings. Tonatiuh only reads with it, but whoever holds the key could change Dnsmasq. Everything else is refused to this key.

### What you will see

- DHCP leases
- Interfaces, gateways and their state (not yet confirmed)

### What you won't see

- There is no lease-only privilege: the Dnsmasq one also lets that user change Dnsmasq

### What the lab found

On OPNsense 26.7 (the official nano image) in a VM, an API key whose user had only «Status: Interfaces» and the Dnsmasq privilege read the interface overview and the DHCP lease of a simulated client (`dnsmasq/leases/search`). A firewall write and a read of the system information were refused (403), and a wrong secret was refused (401). The lab handed out addresses with Dnsmasq; leases from another DHCP server on OPNsense were not checked.

## Report your model

If your model works (or doesn't), tell us with the **Device report** form on GitHub ([.github/ISSUE_TEMPLATE/device_report.yml](../../.github/ISSUE_TEMPLATE/device_report.yml)). Say the OPNsense version and hardware, and what Tonatiuh showed. Never paste IP addresses, MAC addresses, serial numbers, API keys or passwords.
