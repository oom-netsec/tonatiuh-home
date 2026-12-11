# Your router or modem

*Español: [../es/tutorials/your-router.md](../es/tutorials/your-router.md)*

The router is where the internet comes in. Even with nothing added, Tonatiuh measures whether there is internet and whose fault an outage was (**Operations → Health** and **Provider**). Adding the router adds what only it knows: depending on the model, who is connected, and its WAN state and traffic.

## 1. Find your router's guide

In «Add device», search for its brand or model. The entry links to its guide:

| Your router | Guide | In 0.4 |
|---|---|---|
| Any modem with UPnP | [UPnP](../devices/other.md#upnp) | Available; verified on a home modem |
| TP-Link Archer | [Archer](../devices/tp-link.md#archer) | Available; connected clients only; only the AXE75's page is known, and it has no read-only user (see the guide) |
| OpenWrt, GL.iNet | [OpenWrt](../devices/openwrt.md#openwrt), [GL.iNet](../devices/openwrt.md#glinet) | Verified on the vendor's software (OpenWrt only) |
| MikroTik | [RouterOS](../devices/mikrotik.md#routeros) | Verified on the vendor's software |
| OPNsense | [OPNsense](../devices/opnsense.md#opnsense) | Verified on the vendor's software |
| FRITZ!Box, provider routers with TR-064 | [FRITZ!Box](../devices/fritzbox.md#fritzbox), [TR-064](../devices/fritzbox.md#other-tr064) | Available; not verified (public specification only) |
| Netgear Nighthawk, Orbi | [Nighthawk and Orbi](../devices/netgear.md#nighthawk-orbi) | Available; not verified (public specification only) |
| eero, Google or Nest Wifi, Deco | [Cloud mesh](../devices/other.md#cloud-mesh), [Deco](../devices/tp-link.md#deco) | Discovery only |

## 2. Example: a modem with UPnP

The simplest case, and the one most home modems support.

1. In the modem's page, make sure UPnP is on ([UPnP guide](../devices/other.md#upnp)).
2. In «Add device», search for `UPnP` and pick **Modems and routers with UPnP IGD**.
3. Press **Set up the connection**, fill in the modem's address (for example `192.0.2.1`) and press **«Test connection»**.
4. Save.

![The home page with the WAN's download and upload](../img/tutorials/en/your-router-home.png)

Within a minute the home page shows how much is being downloaded and uploaded. UPnP does not list connected devices; for that, see [access points or a Wi-Fi controller](aps-or-controller.md) or a router whose connector reads clients.

## 3. See what your router reads

For a router or controller read by its own connector (OpenWrt, MikroTik, OPNsense, FRITZ!Box and TR-064, Netgear, UniFi, Omada), **Network → «Routers»** («Routers and controllers») shows, for each one, what it read: the system (name, model, version, uptime), the WAN, the clients by how they connect, and its interfaces, access points, switches with their ports and PoE, and gateways. Whatever it did not read says «no data», and a connector that fails shows its error there. Each of those entries in «Add device» also has a «See what it reads» link to this page.

A TP-Link Archer is not on that screen: its connector reads only the connected clients, and its Wi-Fi clients show up in **Network → «Wi-Fi»** with «via TP-Link» as their access point.

![Network → Routers: what each router and controller reads](../img/tutorials/en/your-router-controllers.png)

Next: [a managed switch](managed-switch.md).
