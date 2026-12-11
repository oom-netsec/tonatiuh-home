# Otros equipos

*English: [../../devices/other.md](../../devices/other.md)*

Switches que se leen por SNMP, módems con UPnP, equipos que mandan syslog, Wi-Fi en malla que solo se maneja en la nube, y todo lo demás de tu red.

<a id="snmp-switches-the-common-setup"></a>
## Switches SNMP: la configuración común

Los switches D-Link, Zyxel y HPE Aruba se leen con el conector **snmp**. Lee tablas estándar: puertos (IF-MIB), qué MAC está detrás de cada puerto (BRIDGE y Q-BRIDGE), vecinos (LLDP), PoE (POWER-ETHERNET) y sensores (ENTITY-SENSOR). Nunca escribe. Hasta 8 equipos SNMP.

**Crea el acceso de solo lectura.** Los nombres de los menús cambian entre modelos; busca **SNMP** en la página web del switch (ruta de menú todavía sin confirmar en un firmware concreto).

1. Activa **SNMP v3** y crea un usuario, por ejemplo `tonatiuh-ro`, con nivel de seguridad **authPriv**:
   - autenticación **SHA** o **SHA-256** (Tonatiuh prueba las dos y se queda con la que responde), con `<una contraseña larga y aleatoria>`;
   - privacidad **AES** (o **DES** solo si el switch no ofrece AES; entonces pon **des** para él en «Agregar aparato»), con otra `<una contraseña larga y aleatoria>`;
   - acceso de **solo lectura** (una vista de lectura, sin vista de escritura).
2. Solo si el switch no tiene v3: usa **v2c** con una comunidad de solo lectura (`<una comunidad larga y aleatoria>`, nunca `public`). Viaja en texto claro, y Tonatiuh marca ese switch con ese aviso.
3. Permite SNMP solo desde la dirección de Tonatiuh (suele llamarse equipos de confianza o lista de acceso) (ruta de menú todavía sin confirmar en un firmware concreto).
4. En «Agregar aparato», escribe su dirección y el usuario de solo lectura y presiona «Probar conexión».

Sus datos aparecen en las pantallas de **Switch** y **Energía**, como cualquier otro switch.

**Lo que mostró el laboratorio.** SNMP se probó contra `snmpd` de net-snmp con tablas de switch sembradas, no con un switch de un fabricante: todas esas tablas respondieron por v2c, y las de sistema y puertos por v3 (SHA-256, AES); una comunidad o clave equivocada no obtuvo nada, y las escrituras (`snmpset`) se rechazaron. La configuración de arriba está revisada, pero ningún modelo D-Link, Zyxel o Aruba está verificado todavía.

| Lo que verás | Lo que no |
|---|---|
| Sistema: nombre, modelo, tiempo encendido y temperatura si la publica | Qué cliente está en Wi-Fi y su señal: un switch no lo sabe |
| Cada puerto: enlace, velocidad, tráfico y errores | Lo que cada modelo deja fuera de sus MIB (algunos no publican PoE, temperatura ni LLDP) |
| Qué MAC está detrás de cada puerto, y los vecinos LLDP | La potencia PoE por puerto: solo su estado y su clase |
| PoE por puerto, si el switch lo tiene | |

<a id="d-link"></a>
## D-Link

Switches inteligentes y administrables D-Link **DGS** (DGS-…), con el conector **snmp**. Sigue [la configuración común](#snmp-switches-the-common-setup). Algunos modelos inteligentes solo ofrecen v2c (todavía sin confirmar); entonces usa una comunidad de solo lectura y limítala a la dirección de Tonatiuh.

**Verificado:** todavía no.

<a id="zyxel"></a>
## Zyxel

Switches inteligentes y administrables Zyxel **GS y XGS** (GS1…, GS2…, XGS…, XS…), con el conector **snmp**. Sigue [la configuración común](#snmp-switches-the-common-setup).

**Verificado:** todavía no.

<a id="hpe-aruba"></a>
## HPE Aruba

Switches **Aruba Instant On, ProCurve y CX**, con el conector **snmp**. Sigue [la configuración común](#snmp-switches-the-common-setup). Si tu switch se maneja solo desde una app en la nube y su página local no tiene ajustes de SNMP, Tonatiuh solo lo ve por descubrimiento ([Todo lo demás](#anything-else)) (todavía sin confirmar).

**Verificado:** todavía no.

<a id="upnp"></a>
## UPnP

Módems y routers con **UPnP IGD** (Internet Gateway Device), con el conector **upnp**. Lee el estado de la WAN y su tráfico total, a lo más cada minuto.

**Verificado:** en el equipo, un módem de casa, con Tonatiuh 0.2.

Las preguntas de estado de UPnP no piden usuario, así que no hay usuario de solo lectura que crear.

1. Asegúrate de que UPnP esté activo en el módem.
2. En «Agregar aparato», escribe la dirección del módem (por ejemplo `192.0.2.1`) y presiona «Probar conexión».

UPnP también deja que los programas de tu red abran puertos en el módem. Tonatiuh nunca pide eso, solo lee. Si prefieres UPnP apagado, Tonatiuh no puede leer el módem por esta vía.

| Lo que verás | Lo que no |
|---|---|
| Estado y tráfico de la WAN | Los equipos conectados: UPnP no los lista |
| | El consumo de cada equipo: solo el total del módem |

<a id="syslog"></a>
## Syslog

Cualquier equipo que pueda mandar su registro por **syslog (UDP)**, recibido por el conector **syslog**. Nada se conecta al equipo: él manda, Tonatiuh escucha.

**Verificado:** todavía no.

1. Asegúrate de que el equipo esté en el inventario de Tonatiuh (aprobado). Lo que mandan los equipos fuera del inventario se descarta.
2. En los ajustes del equipo, apunta su syslog a la dirección de Tonatiuh, puerto UDP **5514** (el del instalador; cambia si instalaste con `--syslog-port`).
3. En Tonatiuh, su ficha de «Agregar aparato» ofrece **«Ir a su equipo»**: abre el equipo en **Equipos** y márcalo **«Manda syslog»**.

| Lo que verás | Lo que no |
|---|---|
| Sus mensajes de registro, conforme llegan | Lo que no mandan |

<a id="cloud-mesh"></a>
## Malla en la nube

**Amazon eero** y **Google Wifi / Nest Wifi**. Estos sistemas se manejan solo desde su app en la nube: no tienen una interfaz local que Tonatiuh pueda leer. Se ven **solo por descubrimiento**, como [todo lo demás](#anything-else).

**Verificado:** todavía no.

Nada que configurar: conéctalo a tu red y Tonatiuh lo encuentra.

| Lo que verás | Lo que no |
|---|---|
| Aparece en «En tu red»: dirección, MAC, fabricante y su nombre si lo anuncia | Sus clientes, puertos y tráfico: solo tiene app en la nube, sin interfaz local que Tonatiuh pueda leer |
| Si responde, y desde cuándo | |

<a id="anything-else"></a>
## Todo lo demás

Todo equipo de tu red, aunque no tenga ninguna integración, lo ve el **descubrimiento**: escucha y pregunta con ARP, mDNS, SSDP y WS-Discovery. Lo que encuentra aparece en **Equipos → En tu red** y pasa a **Por aprobar**; entra al inventario solo cuando lo apruebas.

**Verificado:** en el equipo, una red de casa (ARP, mDNS, SSDP y WS-Discovery), con Tonatiuh 0.2.

El descubrimiento solo recorre la subred de la ruta por omisión del servidor, hasta 1024 direcciones. No ve otras subredes ni VLAN, ni los equipos que ni responden ARP ni se anuncian.

1. Nada que configurar: conéctalo a tu red y Tonatiuh lo encuentra.
2. Si tu modelo no está en «Agregar aparato», manda un «Reporte de equipo» (abajo).

| Lo que verás | Lo que no |
|---|---|
| Aparece en «En tu red»: dirección, MAC, fabricante y su nombre si lo anuncia | Sus puertos, clientes y tráfico: sin conector Tonatiuh solo ve lo que muestra la red |
| Si responde, y desde cuándo | |

## Reporta tu modelo

Si tu equipo funciona (o no), o no está en la lista, cuéntanos con el formulario **«Reporte de equipo»** en GitHub ([.github/ISSUE_TEMPLATE/device_report.yml](../../../.github/ISSUE_TEMPLATE/device_report.yml)). Di la marca, el modelo, la versión del firmware y lo que mostró Tonatiuh. **Nunca pegues direcciones IP, MAC, números de serie, contraseñas ni comunidades SNMP.**
