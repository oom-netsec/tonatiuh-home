# AVM FRITZ!Box and TR-064 routers

*Español: [es/devices/fritzbox.md](../es/devices/fritzbox.md)*

TR-064 is a standard local interface that some routers offer to apps on the home network. Tonatiuh reads it with the **tr064** connector.

## FRITZ!Box

AVM FRITZ!Box routers, read over TR-064 by the **tr064** connector.

**Status:** the tr064 connector is available in «Add device». It was built from the public specification only, with no recorded responses, so it is not verified yet.

### Create the read-only user

1. Turn on «Permit access for apps» (TR-064). In the FRITZ!Box page, go to **Home Network → Network → Network Settings**, click **Change Advanced Network Settings**, and tick **Permit access for apps** on the **Access Settings in the Home Network** tab, then **Apply** (per AVM docs for FRITZ!OS 8.51 on the FRITZ!Box 7590).
2. Create a FRITZ!Box user for Tonatiuh. In **System → FRITZ!Box Users**, add a user `tonatiuh-ro` with `<a long random password>`, leave **Access from the internet allowed** off, and first try with **FRITZ!Box settings** unticked (per AVM docs for FRITZ!OS 8.51 on the FRITZ!Box 7590).
   Not yet confirmed: TR-064 may need the «FRITZ!Box Settings» right, and with it the account is no longer read-only. With that right the user can change the FRITZ!Box's settings; Tonatiuh still only reads, but the account itself is not read-only. Tick it only if «Test connection» fails without it, and only if you accept that.
3. In «Add device», fill in its address and that user, then press «Test connection».

### What you will see

- Connected devices
- WAN and its traffic

### What you won't see

- FRITZ!Repeater and mesh details

<a id="other-tr064"></a>
## Other TR-064 routers

Provider routers (from your internet company) that offer TR-064. They are read by the same **tr064** connector.

**Status:** the tr064 connector is available in «Add device». It was built from the public specification only, with no recorded responses, so it is not verified yet on any router.

### Set it up

1. Check in the router's page whether TR-064 can be turned on. It may be called TR-064, "access for applications" or "home network apps" (not yet confirmed). If there is no such option, your provider has it off and Tonatiuh cannot read the router this way (not yet confirmed).
2. If the router lets you create users, create one without the right to change settings; otherwise the least-privilege option is the router's own password, used only to read. As on the FRITZ!Box, TR-064 may need a settings right (not yet confirmed), and with it the account is no longer read-only.
3. In «Add device», fill in its address and the read-only user, then press «Test connection».

### What you will see

- Connected devices
- WAN and its traffic

### What you won't see

- Whether yours answers: many providers turn TR-064 off

If yours does not answer TR-064, the [UPnP](other.md#upnp) guide may still show its WAN state and traffic.

## Report your model

If your model works (or doesn't), tell us with the **Device report** form on GitHub ([.github/ISSUE_TEMPLATE/device_report.yml](../../.github/ISSUE_TEMPLATE/device_report.yml)). Say the brand, model and firmware (FRITZ!OS) version, and what Tonatiuh showed. Never paste IP addresses, MAC addresses, serial numbers or passwords.
