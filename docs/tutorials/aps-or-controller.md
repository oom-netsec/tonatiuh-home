# Access points or a Wi-Fi controller

*Español: [../es/tutorials/aps-or-controller.md](../es/tutorials/aps-or-controller.md)*

Who is on the Wi-Fi, on which access point, and how good their signal is: that is known by the access points, or by the controller that manages them.

## 1. Find your system's guide

| Your Wi-Fi | Guide | In 0.4 |
|---|---|---|
| Cisco Catalyst 9800 embedded controller (EWC) | [EWC](../devices/cisco.md#ewc) | Available |
| UniFi Network (application or console) | [UniFi](../devices/ubiquiti.md#unifi) | Verified on the vendor's software for login, role and site; clients, APs and switches not yet |
| TP-Link Omada controller | [Omada](../devices/tp-link.md#omada) | Verified on the vendor's software for the token and site; clients, APs and switches not yet |
| A router that is also your access point | [Your router](your-router.md) | Depends on the router |
| TP-Link Deco, eero, Google or Nest Wifi | [Deco](../devices/tp-link.md#deco), [Cloud mesh](../devices/other.md#cloud-mesh) | Discovery only |

Cloud-only mesh systems have no local interface to read: Tonatiuh sees each unit on the network, not its clients.

## 2. Example: a controller

Controllers ask for two things: a read-only user and, because they use https, the certificate's **fingerprint**, so Tonatiuh knows it is talking to your controller and nobody else.

1. On the controller, create the read-only user as its guide says (for the EWC: a privilege-1 user for RESTCONF, [EWC guide](../devices/cisco.md#ewc)).
2. Copy the controller's certificate fingerprint (its guide says where).
3. In «Add device», pick your controller, press **Set up the connection**, and fill in its address, the fingerprint and the user.
4. Press **«Test connection»**, then save.

![Wi-Fi: how many clients each access point has, and their signal](../img/tutorials/en/aps-or-controller-wifi.png)

Within a minute the Wi-Fi clients show with their access point, band and signal. What comes in by cable or through another router is not seen by the controller.

Next: [a camera](camera.md).
