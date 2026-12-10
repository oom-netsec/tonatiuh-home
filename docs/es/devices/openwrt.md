# Routers OpenWrt y GL.iNet

*English: [devices/openwrt.md](../../devices/openwrt.md)*

<a id="openwrt"></a>
## OpenWrt

Routers con OpenWrt. Los lee el conector **openwrt** por ubus, a través del servidor web del router (`/ubus`, que atiende rpcd), con un usuario que una ACL de rpcd limita a una lista corta de lecturas.

**Verificado:** en el software del fabricante: OpenWrt 25.12.6 (x86-64, en una VM), Tonatiuh 0.4. El conector lo leyó en vivo en el laboratorio con el usuario de solo lectura y la ACL de abajo. Todavía no en un equipo real, y el Wi-Fi no está verificado (la VM no tiene radios).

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
2. Crea el usuario y átalo a esa ACL. rpcd guarda la contraseña como hash MD5-crypt: hazlo en cualquier computadora con OpenSSL, `openssl passwd -1 '<una contraseña larga y aleatoria>'`, y pega el resultado (empieza con `$1$`) abajo; así lo armó el laboratorio:

   ```sh
   uci add rpcd login
   uci set rpcd.@login[-1].username='tonatiuh-ro'
   uci set rpcd.@login[-1].password='<el hash $1$…>'
   uci add_list rpcd.@login[-1].read='tonatiuh-ro'
   uci commit rpcd
   /etc/init.d/rpcd restart
   ```

3. En «Agregar aparato», escribe la dirección del router (por ejemplo `https://192.0.2.1`), el usuario de solo lectura `tonatiuh-ro` y su contraseña, y presiona «Probar». Por https, «Probar» muestra la huella del certificado que vio para que la fijes en el campo de la huella.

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

Los routers GL.iNet (GL-…) llevan OpenWrt adentro. Los lee el mismo conector **openwrt**, por la interfaz de OpenWrt (LuCI y ubus), no por la página de administración propia de GL.iNet.

**Estado:** el conector openwrt ya está disponible en «Agregar aparato». No está verificado en GL.iNet: el laboratorio verificó la imagen oficial de OpenWrt, no el firmware de GL.iNet.

### Crea el usuario de solo lectura

1. Activa los ajustes avanzados de OpenWrt (LuCI) y sigue los pasos de OpenWrt. En la página de administración de GL.iNet, ve a **SYSTEM → Advanced Settings** y haz clic en **Go To LuCI** (según la documentación de GL.iNet para el firmware 4.x); luego sigue [los pasos de OpenWrt](#openwrt) de arriba por SSH.
2. En «Agregar aparato», elige la entrada de GL.iNet, escribe la dirección del router, el usuario de solo lectura y su contraseña, y presiona «Probar».

### Lo que verás

- Lo mismo que OpenWrt: clientes DHCP y Wi-Fi, interfaces y sistema

### Lo que no verás

- Clientes y radios Wi-Fi: aún sin verificar en el software del fabricante (las VMs del laboratorio no tienen radios)
- Solo por la interfaz de OpenWrt (LuCI/ubus), no por la página propia de GL.iNet

## Reporta tu modelo

Si tu modelo funciona (o no), cuéntanos con el formulario **Device report** («Reporte de equipo») en GitHub ([.github/ISSUE_TEMPLATE/device_report.yml](../../../.github/ISSUE_TEMPLATE/device_report.yml)). Di la marca, el modelo y la versión de OpenWrt o del firmware, y qué mostró Tonatiuh. Nunca pegues direcciones IP, direcciones MAC, números de serie ni contraseñas.
