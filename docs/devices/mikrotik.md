# MikroTik

*Español: [es/devices/mikrotik.md](../es/devices/mikrotik.md)*

## RouterOS

RouterOS 7: routers, CHR, and CRS switches in router mode. They are read by the **mikrotik** connector over RouterOS's REST API (https).

**Verified:** on the vendor's software: RouterOS 7.25.3 (CHR, in a VM), Tonatiuh 0.4. The connector read it live in the lab with the read-only group below, over plain http on the `www` service. https on `www-ssl` (step 2) is the recommended setup, but it is not what the lab ran. Not yet on real hardware, and Wi-Fi is not verified (the VM has no radios).

### Create the read-only user

1. Create a group with only read, api and rest-api, and a user in it. In a terminal on the router (WinBox, WebFig or SSH), with Tonatiuh at 192.0.2.10 as an example:

   ```text
   /user group add name=tonatiuh-read policy=read,api,rest-api
   /user add name=tonatiuh-ro group=tonatiuh-read address=192.0.2.10/32 password="<a long random password>"
   ```

   The `read` policy lets the user see the configuration and state but not change them. `address` lets the user sign in only from Tonatiuh's address (per MikroTik docs for RouterOS 7.26).
2. Turn on the www-ssl service (https) and pin its fingerprint: over www (http) the password travels unencrypted. www-ssl needs a certificate; if the router has none, one signed by a certificate authority you create on the router itself is enough, as below (per MikroTik docs for RouterOS 7.26):

   ```text
   /certificate add name=tonatiuh-ca common-name=tonatiuh-ca key-usage=key-cert-sign,crl-sign
   /certificate sign tonatiuh-ca
   /certificate add name=router-https common-name=router.example
   /certificate sign router-https ca=tonatiuh-ca
   /ip service set www-ssl certificate=router-https disabled=no
   ```

3. In «Add device», fill in the router's address (for example `https://192.0.2.1`), the read-only user `tonatiuh-ro` and its password, then press «Test connection». «Test connection» shows the certificate fingerprint it saw so you can pin it; without a pinned fingerprint nothing is read over https.

### What you see

- DHCP leases and interfaces
- Wi-Fi and CAPsMAN clients
- Its name, model, version and uptime

### What you don't see

- RouterOS 6: it has no REST API
- CPU and memory: not read
- Wi-Fi clients and radios: not verified on the vendor's software yet (the lab VMs have no radios)

### What the lab found

On RouterOS 7.25.3 CHR (MikroTik's official image) in a VM, a user in a read-only group read `system/resource`, the interfaces and the DHCP lease of a simulated client over REST, on plain http (the `www` service, not `www-ssl`). A write (adding an address) was refused with "not enough permissions", and a wrong password was refused. The group needs all three policies, `read,api,rest-api`: without `api`, RouterOS 7.25.3 answers 500 to every REST request. CHR has no Wi-Fi radios in a VM, so Wi-Fi and CAPsMAN clients could not be shown.

## Report your model

If your model works (or doesn't), tell us with the **Device report** form on GitHub ([.github/ISSUE_TEMPLATE/device_report.yml](../../.github/ISSUE_TEMPLATE/device_report.yml)). Say the brand, model and RouterOS version, and what Tonatiuh showed. Never paste IP addresses, MAC addresses, serial numbers or passwords.
