# Tu router o módem

*English: [../../tutorials/your-router.md](../../tutorials/your-router.md)*

El router es por donde entra internet. Aun sin agregar nada, Tonatiuh mide si hay internet y de quién fue la falla cuando se cae (**Operación → Salud** y **Proveedor**). Agregar el router suma lo que solo él sabe: según el modelo, quién está conectado, y el estado y el tráfico de la WAN.

## 1. Encuentra la guía de tu router

En «Agregar aparato», busca su marca o modelo. La entrada enlaza a su guía:

| Tu router | Guía | En la 0.4 |
|---|---|---|
| Cualquier módem con UPnP | [UPnP](../devices/other.md#upnp) | Disponible; verificado en un módem de casa |
| TP-Link Archer | [Archer](../devices/tp-link.md#archer) | Disponible; solo los equipos conectados; solo se conoce la página del AXE75, y no tiene usuario de solo lectura (mira la guía) |
| OpenWrt, GL.iNet | [OpenWrt](../devices/openwrt.md#openwrt), [GL.iNet](../devices/openwrt.md#glinet) | Verificado en el software del fabricante (solo OpenWrt) |
| MikroTik | [RouterOS](../devices/mikrotik.md#routeros) | Verificado en el software del fabricante |
| OPNsense | [OPNsense](../devices/opnsense.md#opnsense) | Verificado en el software del fabricante |
| FRITZ!Box, routers del proveedor con TR-064 | [FRITZ!Box](../devices/fritzbox.md#fritzbox), [TR-064](../devices/fritzbox.md#other-tr064) | Disponible; sin verificar (solo la especificación pública) |
| Netgear Nighthawk, Orbi | [Nighthawk y Orbi](../devices/netgear.md#nighthawk-orbi) | Disponible; sin verificar (solo la especificación pública) |
| eero, Google o Nest Wifi, Deco | [Malla en la nube](../devices/other.md#cloud-mesh), [Deco](../devices/tp-link.md#deco) | Solo por descubrimiento |

## 2. Ejemplo: un módem con UPnP

El caso más sencillo, y el que aceptan casi todos los módems de casa.

1. En la página del módem, asegúrate de que UPnP esté activo ([guía de UPnP](../devices/other.md#upnp)).
2. En «Agregar aparato», busca `UPnP` y elige la entrada de módems y routers con UPnP IGD.
3. Presiona **Configurar la conexión**, escribe la dirección del módem (por ejemplo `192.0.2.1`) y presiona **«Probar conexión»**.
4. Guarda.

![La portada con la bajada y la subida de la WAN](../../img/tutorials/es/your-router-home.png)

En un minuto la portada muestra cuánto se está bajando y subiendo. UPnP no lista los equipos conectados; para eso, mira [puntos de acceso o un controlador Wi-Fi](aps-or-controller.md) o un router cuyo conector lea clientes.

## 3. Mira lo que lee tu router

En un router o un controlador que lee su propio conector (OpenWrt, MikroTik, OPNsense, FRITZ!Box y TR-064, Netgear, UniFi, Omada), **Red → «Routers»** («Routers y controladores») muestra, de cada uno, lo que leyó: el sistema (nombre, modelo, versión, tiempo encendido), la WAN, los clientes según cómo se conectan, y sus interfaces, puntos de acceso, switches con sus puertos y PoE, y gateways. Lo que no leyó dice «sin datos», y un conector que falla muestra ahí su error. Cada una de esas fichas de «Agregar aparato» tiene además el enlace «Ver lo que lee» a esta página.

Un TP-Link Archer no está en esa pantalla: su conector lee solo los clientes conectados, y sus clientes de Wi-Fi aparecen en **Red → «Wi-Fi»** con «vía TP-Link» como punto de acceso.

![Red → Routers: lo que lee cada router y controlador](../../img/tutorials/es/your-router-controllers.png)

Sigue: [un switch administrable](managed-switch.md).
