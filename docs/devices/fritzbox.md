# AVM FRITZ!Box and TR-064 routers

*Español: [es/devices/fritzbox.md](../es/devices/fritzbox.md)*

TR-064 is a standard local interface that some routers offer to apps on the home network. Tonatiuh will read it with the **tr064** connector.

## FRITZ!Box

AVM FRITZ!Box routers, read over TR-064 by the **tr064** connector.

**Status:** the tr064 connector is coming in a later update. Nothing is verified yet, and «Add device» shows it as not available. It was built from the public specification; no real responses have been recorded yet. You can prepare the user now.

### Create the read-only user

1. Turn on «Allow access for applications» (TR-064). In the FRITZ!Box page it is in the home network's network settings (**Home Network → Network → Network Settings**, with the advanced view on) (menu path not yet confirmed against a specific firmware).
2. Create a FRITZ!Box user without settings rights (not yet confirmed). In **System → FRITZ!Box Users**, add a user `tonatiuh-ro` with `<a long random password>`, leave **FRITZ!Box Settings** unticked, and give it no access from the internet (menu path not yet confirmed against a specific firmware).
3. When the connector arrives: in «Add device», fill in its address and the read-only user, then press «Test».

### What you will see

- Connected devices
- WAN and its traffic

### What you won't see

- FRITZ!Repeater and mesh details

<a id="other-tr064"></a>
## Other TR-064 routers

Provider routers (from your internet company) that offer TR-064. They will be read by the same **tr064** connector.

**Status:** the tr064 connector is coming in a later update. Nothing is verified yet, on any router.

### Set it up

1. Check in the router's page whether TR-064 can be turned on. It may be called TR-064, "access for applications" or "home network apps" (not yet confirmed). If there is no such option, your provider has it off and Tonatiuh cannot read the router this way (not yet confirmed).
2. If the router lets you create users, create one without the right to change settings; otherwise the least-privilege option is the router's own password, used only to read.
3. When the connector arrives: in «Add device», fill in its address and the read-only user, then press «Test».

### What you will see

- Connected devices
- WAN and its traffic

### What you won't see

- Whether yours answers: many providers turn TR-064 off

If yours does not answer TR-064, the [UPnP](other.md#upnp) guide may still show its WAN state and traffic.

## Report your model

If your model works (or doesn't), tell us with the **Device report** form on GitHub ([.github/ISSUE_TEMPLATE/device_report.yml](../../.github/ISSUE_TEMPLATE/device_report.yml)). Say the brand, model and firmware (FRITZ!OS) version, and what Tonatiuh showed. Never paste IP addresses, MAC addresses, serial numbers or passwords.
