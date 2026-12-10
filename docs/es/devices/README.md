# Aparatos que Tonatiuh lee

*English: [devices/README.md](../../devices/README.md)*

<!-- Generado por `release/device_matrix.py` a partir de `contract/devices.yaml` (el mismo catálogo que busca «Agregar aparato»). No se edita a mano: se cambia el catálogo y se corre el guion. -->

Todo es de solo lectura. «Verificado» dice hasta dónde se probó cada uno, en qué y con qué versión de Tonatiuh; no se promete más. Un aparato que no está en la lista igual se ve en la red: mira [Todo lo demás](other.md#anything-else). Para contarnos cómo te fue con tu modelo, abre un issue «Device report».

Niveles, de más a menos: **hardware real**; **el software del fabricante** en una VM o un contenedor; **respuestas reales grabadas**, reproducidas; **el reporte de una persona**.

| Marca | Familia | Modelos | Lo lee | Verificado | Guía |
|---|---|---|---|---|---|
| Cisco | Catalyst switches with IOS | `Catalyst *`, `WS-C*`, `C9200*`, `C9300*`, `IE-*` | `cisco-ios` | Todavía no | [guía](cisco.md#ios-switches) |
| Cisco | Small Business and CBS switches | `SG*`, `CBS*` | `snmp` | Todavía no | [guía](cisco.md#small-business) |
| Cisco | Catalyst 9800 embedded wireless controller (EWC) | `C9800*`, `EWC*`, `C91*AXI*` | `cisco-ewc` | Todavía no | [guía](cisco.md#ewc) |
| TP-Link | Archer routers | `Archer AXE75`, `AXE5400` | `tplink` | Todavía no | [guía](tp-link.md#archer) |
| TP-Link | JetStream and Omada switches (standalone) | `T*G-*`, `TL-SG2*`, `TL-SG3*`, `TL-SX*`, `SG2*`, `SG3*` | `snmp` | Todavía no | [guía](tp-link.md#jetstream) |
| TP-Link | Omada controller (software, OC hardware controller or gateway) | `Omada*`, `OC*`, `ER*` | `omada` | el software del fabricante (VM o contenedor) (Omada Network Application 6.3.0.112, in a VM: token, Viewer role and site (nothing adopted)), Tonatiuh 0.4 | [guía](tp-link.md#omada) |
| TP-Link | Easy Smart switches | `TL-SG1*E`, `TL-SG1*PE` | solo descubrimiento | Todavía no | [guía](tp-link.md#easy-smart) |
| TP-Link | Deco mesh | `Deco*` | solo descubrimiento | Todavía no | [guía](tp-link.md#deco) |
| TP-Link | Tapo cameras | `Tapo C*`, `C1*`, `C2*`, `C5*` | `tapo` | Todavía no | [guía](cameras.md#tapo) |
| Netgear | Smart and managed switches | `GS7*`, `GS3*`, `GS5*`, `GS1*T*`, `GC*`, `M4*`, `MS5*`, `XS7*` | `snmp` | Todavía no | [guía](netgear.md#managed-switches) |
| Netgear | Plus switches | `GS1*E`, `GS3*E`, `GS1*PE`, `JGS5*E` | solo descubrimiento | Todavía no | [guía](netgear.md#plus) |
| Netgear | Nighthawk and Orbi routers | `R6*`, `R7*`, `R8*`, `RAX*`, `RBR*`, `RBK*`, `RBE*` | `netgear` | Todavía no | [guía](netgear.md#nighthawk-orbi) |
| MikroTik | RouterOS 7 (routers, CHR and CRS in router mode) | `*` | `mikrotik` | el software del fabricante (VM o contenedor) (RouterOS 7.25.3 (CHR, in a VM)), Tonatiuh 0.4 | [guía](mikrotik.md#routeros) |
| Ubiquiti | UniFi Network (application or console) | `*` | `unifi` | el software del fabricante (VM o contenedor) (UniFi Network 10.6.109 application, in a VM: login, role and site (nothing adopted)), Tonatiuh 0.4 | [guía](ubiquiti.md#unifi) |
| Ubiquiti | EdgeSwitch and standalone switches (SNMP) | `ES-*`, `EdgeSwitch*`, `USW-*` | `snmp` | Todavía no | [guía](ubiquiti.md#snmp) |
| OpenWrt | OpenWrt routers | `*` | `openwrt` | el software del fabricante (VM o contenedor) (OpenWrt 25.12.6 (x86-64, in a VM)), Tonatiuh 0.4 | [guía](openwrt.md#openwrt) |
| GL.iNet | GL.iNet routers (OpenWrt inside) | `GL-*` | `openwrt` | Todavía no | [guía](openwrt.md#glinet) |
| OPNsense | OPNsense firewalls | `*` | `opnsense` | el software del fabricante (VM o contenedor) (OPNsense 26.7 (nano image, in a VM)), Tonatiuh 0.4 | [guía](opnsense.md#opnsense) |
| AVM | FRITZ!Box | `FRITZ!Box *`, `FRITZ!Box*` | `tr064` | Todavía no | [guía](fritzbox.md#fritzbox) |
| cualquiera | Provider routers with TR-064 | `*` | `tr064` | Todavía no | [guía](fritzbox.md#other-tr064) |
| D-Link | DGS smart and managed switches | `DGS-*` | `snmp` | Todavía no | [guía](other.md#d-link) |
| Zyxel | GS and XGS smart and managed switches | `GS1*`, `GS2*`, `XGS*`, `XS*` | `snmp` | Todavía no | [guía](other.md#zyxel) |
| HPE Aruba | Aruba Instant On, ProCurve and CX switches | `*` | `snmp` | Todavía no | [guía](other.md#hpe-aruba) |
| Dahua | DVRs and NVRs | `DH-*`, `XVR*`, `NVR*`, `HCVR*` | `dahua` | Todavía no | [guía](cameras.md#dahua) |
| Hikvision | Cameras and NVRs | `DS-*` | `onvif` | Todavía no | [guía](cameras.md#hikvision) |
| cualquiera | ONVIF Profile S cameras | `*` | `onvif` | Todavía no | [guía](cameras.md#onvif) |
| cualquiera | RTSP cameras | `*` | `rtsp` | Todavía no | [guía](cameras.md#rtsp) |
| cualquiera | Network printers (IPP) | `*` | `ipp` | hardware real (a network printer), Tonatiuh 0.2 | [guía](printers.md#ipp) |
| Bambu Lab | 3D printers linked to a Bambu account | `X1*`, `P1*`, `A1*` | `bambu` | Todavía no | [guía](printers.md#bambu) |
| cualquiera | PCs and servers with an agent | `*` | `agent` | Todavía no | [guía](pcs.md#agent) |
| cualquiera | Modems and routers with UPnP IGD | `*` | `upnp` | hardware real (a home modem), Tonatiuh 0.2 | [guía](other.md#upnp) |
| cualquiera | Devices that send syslog | `*` | `syslog` | Todavía no | [guía](other.md#syslog) |
| Amazon | eero mesh | `eero*` | solo descubrimiento | Todavía no | [guía](other.md#cloud-mesh) |
| Google | Google Wifi and Nest Wifi | `*Wifi*` | solo descubrimiento | Todavía no | [guía](other.md#cloud-mesh) |
| cualquiera | Anything else | `*` | solo descubrimiento | hardware real (a home network (ARP, mDNS, SSDP and WS-Discovery)), Tonatiuh 0.2 | [guía](other.md#anything-else) |

