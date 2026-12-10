# Tu router o módem

*English: [../../tutorials/your-router.md](../../tutorials/your-router.md)*

El router es por donde entra internet. Aun sin agregar nada, Tonatiuh mide si hay internet y de quién fue la falla cuando se cae (**Operación → Salud** y **Proveedor**). Agregar el router suma lo que solo él sabe: el tráfico de la WAN y, en algunos modelos, quién está conectado.

## 1. Encuentra la guía de tu router

En «Agregar aparato», busca su marca o modelo. La entrada enlaza a su guía:

| Tu router | Guía | En la 0.4 |
|---|---|---|
| Cualquier módem con UPnP | [UPnP](../devices/other.md#upnp) | Disponible; verificado en un módem de casa |
| TP-Link Archer | [Archer](../devices/tp-link.md#archer) | Disponible; solo se conoce la página del AXE75, y no tiene usuario de solo lectura (mira la guía) |
| OpenWrt, GL.iNet | [OpenWrt](../devices/openwrt.md#openwrt), [GL.iNet](../devices/openwrt.md#glinet) | Disponible; todavía sin verificar en un equipo real |
| MikroTik | [RouterOS](../devices/mikrotik.md#routeros) | Disponible; todavía sin verificar en un equipo real |
| OPNsense | [OPNsense](../devices/opnsense.md#opnsense) | Llega pronto |
| FRITZ!Box, routers del proveedor con TR-064 | [FRITZ!Box](../devices/fritzbox.md#fritzbox), [TR-064](../devices/fritzbox.md#other-tr064) | Llega pronto |
| Netgear Nighthawk, Orbi | [Nighthawk y Orbi](../devices/netgear.md#nighthawk-orbi) | Llega pronto |
| eero, Google o Nest Wifi, Deco | [Malla en la nube](../devices/other.md#cloud-mesh), [Deco](../devices/tp-link.md#deco) | Solo por descubrimiento |

«Llega pronto» quiere decir que el conector todavía no está en la 0.4: puedes preparar el usuario de solo lectura con la guía, pero no configurarlo en Tonatiuh.

## 2. Ejemplo: un módem con UPnP

El caso más sencillo, y el que aceptan casi todos los módems de casa.

1. En la página del módem, asegúrate de que UPnP esté activo ([guía de UPnP](../devices/other.md#upnp)).
2. En «Agregar aparato», busca `UPnP` y elige la entrada de módems y routers con UPnP IGD.
3. Presiona **Configurar la conexión**, escribe la dirección del módem (por ejemplo `192.0.2.1`) y presiona **«Probar»**.
4. Guarda.

<!-- screenshot: la portada con la bajada y la subida de la WAN leídas del módem, demo data only -->

En un minuto la portada muestra cuánto se está bajando y subiendo. UPnP no lista los equipos conectados; para eso, mira [puntos de acceso o un controlador Wi-Fi](aps-or-controller.md) o un router cuyo conector lea clientes.

Sigue: [un switch administrable](managed-switch.md).
