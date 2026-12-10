# Routers OpenWrt y GL.iNet

*English: [devices/openwrt.md](../../devices/openwrt.md)*

<a id="openwrt"></a>
## OpenWrt

Routers con OpenWrt. Los leerá el conector **openwrt** por ubus, a través del servidor web del router (`/ubus`, que atiende rpcd), con un usuario que una ACL de rpcd limita a una lista corta de lecturas.

**Estado:** el conector openwrt llega en una actualización próxima. Todavía no hay nada verificado, y «Agregar aparato» lo muestra como no disponible. Ya puedes preparar el usuario de solo lectura.

### Crea el usuario de solo lectura

1. Instala la ACL de solo lectura de rpcd de esta guía y crea su usuario. Entra al router por SSH y escribe este archivo como `/usr/share/rpcd/acl.d/tonatiuh-ro.json`:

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

   Solo tiene una sección `read`: nada de `write` ni acceso a `uci`, así que el usuario no puede leer ni cambiar los archivos de configuración. Entrar (`session login`) no necesita renglón: rpcd lo permite a todos.
2. Crea el usuario y átalo a esa ACL. `uhttpd -m` convierte la contraseña en el hash que guarda rpcd:

   ```sh
   uci add rpcd login
   uci set rpcd.@login[-1].username='tonatiuh-ro'
   uci set rpcd.@login[-1].password="$(uhttpd -m '<una contraseña larga y aleatoria>')"
   uci add_list rpcd.@login[-1].read='tonatiuh-ro'
   uci commit rpcd
   /etc/init.d/rpcd restart
   ```

3. Cuando llegue el conector: en «Agregar aparato», escribe su dirección y el usuario de solo lectura y presiona «Probar». Por https, «Probar» muestra la huella del certificado que vio para que la fijes.

Una imagen normal de OpenWrt con LuCI ya trae lo necesario (`uhttpd` con ubus, y rpcd con sus objetos `luci-rpc` e `iwinfo`).

### Lo que verás

- Clientes DHCP
- Clientes Wi-Fi con su señal
- Interfaces y sistema

### Lo que no verás

- Clientes y radios Wi-Fi: aún sin verificar en el software del fabricante (las VMs del laboratorio no tienen radios)
- Sin la ACL de rpcd para el usuario de Tonatiuh, no ve nada

### Lo que encontró el laboratorio

Con OpenWrt 25.12.6 (la imagen oficial x86-64) en una VM, un usuario limitado por una ACL de rpcd entró por ubus; respondieron `system board` y `network.interface dump`, el arrendamiento DHCP de un cliente simulado apareció en `luci-rpc getDHCPLeases`, e `iwinfo devices` respondió sin aparatos. Una escritura (`uci set`) fue rechazada con "Access denied". La ACL del laboratorio también dejaba leer parte de la configuración por `uci`; el conector no lo necesita, así que el archivo de arriba lo deja fuera. Una VM no tiene radios Wi-Fi, así que no se pudieron mostrar clientes Wi-Fi (`iwinfo assoclist`).

<a id="glinet"></a>
## Routers GL.iNet

Los routers GL.iNet (GL-…) llevan OpenWrt adentro. Los leerá el mismo conector **openwrt**, por la interfaz de OpenWrt (LuCI y ubus), no por la página de administración propia de GL.iNet.

**Estado:** el conector openwrt llega en una actualización próxima. Todavía no hay nada verificado, ni en GL.iNet ni en otro lado.

### Crea el usuario de solo lectura

1. Activa los ajustes avanzados de OpenWrt (LuCI) y sigue los pasos de OpenWrt. En la página de administración de GL.iNet, los ajustes avanzados (casi siempre en **System**) instalan o abren LuCI; luego sigue [los pasos de OpenWrt](#openwrt) de arriba por SSH.
2. Cuando llegue el conector: en «Agregar aparato», escribe su dirección y el usuario de solo lectura y presiona «Probar».

### Lo que verás

- Lo mismo que OpenWrt: clientes DHCP y Wi-Fi, interfaces y sistema

### Lo que no verás

- Clientes y radios Wi-Fi: aún sin verificar en el software del fabricante (las VMs del laboratorio no tienen radios)
- Solo por la interfaz de OpenWrt (LuCI/ubus), no por la página propia de GL.iNet

## Reporta tu modelo

Si tu modelo funciona (o no), cuéntanos con el formulario **Device report** («Reporte de equipo») en GitHub ([.github/ISSUE_TEMPLATE/device_report.yml](../../../.github/ISSUE_TEMPLATE/device_report.yml)). Di la marca, el modelo y la versión de OpenWrt o del firmware, y qué mostró Tonatiuh. Nunca pegues direcciones IP, direcciones MAC, números de serie ni contraseñas.
