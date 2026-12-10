# OpenWrt and GL.iNet routers

*Español: [es/devices/openwrt.md](../es/devices/openwrt.md)*

## OpenWrt

Routers running OpenWrt. They are read by the **openwrt** connector over ubus, through the router's web server (`/ubus`, served by rpcd), with a user that an rpcd ACL limits to a short list of reads.

**Verified:** on the vendor's software: OpenWrt 25.12.6 (x86-64, in a VM), Tonatiuh 0.4. The connector read it live in the lab with the read-only user and the ACL below. Not yet on real hardware, and Wi-Fi is not verified (the VM has no radios).

### Create the read-only user

1. Install the read-only rpcd ACL from this guide and create its user. Connect to the router over SSH and write this file as `/usr/share/rpcd/acl.d/tonatiuh-ro.json`:

   ```json
   {
     "tonatiuh-ro": {
       "description": "Tonatiuh: read only",
       "read": {
         "ubus": {
           "system": ["board", "info"],
           "luci-rpc": ["getDHCPLeases", "getNetworkDevices"],
           "network.interface": ["dump"],
           "iwinfo": ["devices", "info", "assoclist"]
         }
       }
     }
   }
   ```

   It has only a `read` section: no `write`, and no access to `uci`, so the user cannot read or change the configuration files. Signing in (`session login`) needs no entry: rpcd allows it for everyone.
2. Create the user and tie it to that ACL. rpcd stores the password as an MD5-crypt hash: make it on any computer with OpenSSL, `openssl passwd -1 '<a long random password>'`, and paste the result (starting with `$1$`) below; this is how the lab set it up:

   ```sh
   uci add rpcd login
   uci set rpcd.@login[-1].username='tonatiuh-ro'
   uci set rpcd.@login[-1].password='<the $1$… hash>'
   uci add_list rpcd.@login[-1].read='tonatiuh-ro'
   uci commit rpcd
   /etc/init.d/rpcd restart
   ```
3. In «Add device», fill in the router's address (for example `https://192.0.2.1`), the read-only user `tonatiuh-ro` and its password, then press «Test». Over https, «Test» shows the certificate fingerprint it saw so you can pin it in the fingerprint field.

A standard OpenWrt image with LuCI already has what this needs (`uhttpd` with ubus, and rpcd with its `luci-rpc` and `iwinfo` objects).

### What you see

- DHCP clients
- Wi-Fi clients with their signal
- Interfaces and system

### What you don't see

- Wi-Fi clients and radios: not verified on the vendor's software yet (the lab VMs have no radios)
- Without the rpcd ACL for Tonatiuh's user, it sees nothing

### What the lab found

On OpenWrt 25.12.6 (the official x86-64 image) in a VM, a user limited by an rpcd ACL signed in over ubus; `system board` and `network.interface dump` answered, the DHCP lease of a simulated client showed up in `luci-rpc getDHCPLeases`, and `iwinfo devices` answered with no devices. A write (`uci set`) was refused with "Access denied". The lab's ACL also allowed reading some `uci` configuration; the connector does not need it, so the file above leaves it out. A VM has no Wi-Fi radios, so Wi-Fi clients (`iwinfo assoclist`) could not be shown.

<a id="glinet"></a>
## GL.iNet routers

GL.iNet routers (GL-…) run OpenWrt inside. They are read by the same **openwrt** connector, through the OpenWrt interface (LuCI and ubus), not GL.iNet's own admin page.

**Status:** the openwrt connector is available in «Add device». It is not verified on GL.iNet: the lab verified the official OpenWrt image, not GL.iNet's firmware.

### Create the read-only user

1. Turn on the advanced OpenWrt settings (LuCI) and follow the OpenWrt steps. In GL.iNet's admin page, go to **SYSTEM → Advanced Settings** and click **Go To LuCI** (per GL.iNet docs for firmware 4.x); then follow [the OpenWrt steps](#openwrt) above over SSH.
2. In «Add device», pick the GL.iNet entry, fill in the router's address, the read-only user and its password, then press «Test».

### What you see

- The same as OpenWrt: DHCP and Wi-Fi clients, interfaces and system

### What you don't see

- Wi-Fi clients and radios: not verified on the vendor's software yet (the lab VMs have no radios)
- Only through the OpenWrt interface (LuCI/ubus), not GL.iNet's own page

## Report your model

If your model works (or doesn't), tell us with the **Device report** form on GitHub ([.github/ISSUE_TEMPLATE/device_report.yml](../../.github/ISSUE_TEMPLATE/device_report.yml)). Say the brand, model and OpenWrt or firmware version, and what Tonatiuh showed. Never paste IP addresses, MAC addresses, serial numbers or passwords.
