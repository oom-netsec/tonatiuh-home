# Netgear

*English: [devices/netgear.md](../../devices/netgear.md)*

Netgear tiene switches que Tonatiuh lee por SNMP, switches Plus que solo puede ver en la red y routers Nighthawk y Orbi que lee con su propio conector.

<a id="managed-switches"></a>
## Switches inteligentes y administrables

Switches inteligentes y administrables (GS1…T…, GS3…T…, GS5…T…, GS7…T…, GSM…, GC…, M4…, MS5…, XS7…T…). Los lee el conector genérico **snmp**, con MIB estándar (IF-MIB, BRIDGE y Q-BRIDGE, LLDP, POWER-ETHERNET, ENTITY-SENSOR).

**Verificado:** todavía no en un switch Netgear real. La lectura SNMP genérica se comprobó en el laboratorio contra net-snmp con tablas de switch sembradas, no con el firmware de Netgear.

### Crea el usuario de solo lectura

1. Activa SNMP v3 con un usuario de solo lectura (authPriv). Los ajustes de SNMP suelen estar en **System → SNMP** en la página web (ruta de menú todavía sin confirmar en un firmware concreto). Elige autenticación SHA y privacidad AES si el switch las ofrece. En algunos modelos SNMPv3 va atado a una cuenta existente en vez de a un usuario aparte: entonces usa la cuenta de solo lectura (invitado) del switch si la tiene, nunca la de administrador (todavía sin confirmar).
2. Solo si el switch no tiene v3, o v3 solo funciona con la cuenta de administrador: v2c con una comunidad de solo lectura (viaja en texto claro). Usa una comunidad larga y aleatoria, nunca `public`.
3. Permítelo solo desde la dirección de Tonatiuh (el equipo permitido de la comunidad o la lista de acceso de administración) (ruta de menú todavía sin confirmar en un firmware concreto).
4. En «Agregar aparato», escribe su dirección y el usuario de solo lectura y presiona «Probar conexión».

Tonatiuh prueba SHA-1 y SHA-256 para la autenticación y se queda con el que acepte el switch; la privacidad es AES 128, o DES si pones **des** para un switch que no ofrece AES (Tonatiuh nunca cae a DES por su cuenta). Las dos contraseñas necesitan al menos 8 caracteres. Se pueden agregar hasta 8 switches SNMP.

### Lo que ves

- Sistema: nombre, modelo, tiempo encendido y temperatura si la publica
- Cada puerto: enlace, velocidad, tráfico y errores
- Qué MAC está detrás de cada puerto, y los vecinos LLDP
- PoE por puerto, si el switch lo tiene

### Lo que no ves

- Qué cliente está en Wi-Fi y su señal: un switch no lo sabe
- Lo que cada modelo deja fuera de sus MIB (algunos no publican PoE, temperatura ni LLDP)
- La potencia PoE por puerto: la MIB estándar solo tiene su estado y su clase

<a id="plus"></a>
## Switches Plus

Switches Plus (GS1…E, GS3…E, GS1…EP, GS3…EP, GS3…EPP, GS1…PE, GS1…EMX, JGS5…E, JGS5…PE). Tonatiuh solo los ve por **descubrimiento**.

Los switches Plus no tienen SNMP, y la utilidad de configuración de Netgear no es una interfaz que Tonatiuh pueda leer, así que no hay forma de entrar solo a leer.

### Prepáralo

1. Nada que configurar: conéctalo a tu red y Tonatiuh lo encuentra.

### Lo que ves

- Aparece en «En tu red»: dirección, MAC, fabricante y su nombre si lo anuncia
- Si responde, y desde cuándo

### Lo que no ves

- Sus puertos y tráfico: los switches Plus no tienen SNMP
- El descubrimiento solo mira la subred de la ruta por defecto (hasta 1024 direcciones)

<a id="nighthawk-orbi"></a>
## Routers Nighthawk y Orbi

Routers Nighthawk y Orbi (R6…, R7…, R8…, RAX…, RBR…, RBK…, RBE…). Los lee el conector **netgear** por la interfaz SOAP de los routers.

**Estado:** el conector netgear ya está disponible en «Agregar aparato». Se hizo solo a partir de la especificación pública, sin respuestas grabadas, así que todavía no está verificado.

### Prepáralo

Estos routers no tienen usuario de solo lectura, así que la opción con menos privilegios es la contraseña de administrador, usada solo para leer. Tonatiuh nunca cambia un ajuste con ella, y la guarda cifrada en su almacén.

> **Por http, la contraseña de administrador del router viaja sin cifrar.** La interfaz SOAP manda el usuario y la contraseña en cada inicio de sesión. Con `http://` (puerto 5000 u 80), cualquiera que pueda observar la red de tu casa puede leer la contraseña completa de administrador de tu router, en cada inicio de sesión. Usa https si tu router lo ofrece; Tonatiuh lo avisa en el aparato cuando lee por http.

1. Ten a la mano la contraseña de administrador del router.
2. Si el router tiene https, úsalo y fija su huella: por http la contraseña viaja sin cifrar. Entonces escribe su dirección con https y el puerto de su página https (lo dice el manual de tu router), por ejemplo `https://192.0.2.1:<puerto>`. Solo si tu router no tiene https, usa `http://192.0.2.1:5000`, sabiendo que la contraseña cruza la red sin cifrar.
3. En «Agregar aparato», escribe su dirección y la contraseña de administrador y presiona «Probar conexión». Por https, el primer «Probar conexión» no lee nada y muestra la huella (SHA-256) del certificado del router: revísala, pégala en el campo de la huella y presiona «Probar conexión» otra vez. Desde entonces Tonatiuh solo habla con un router con ese certificado. La contraseña se usa solo para leer.

### Lo que verás

- Equipos conectados, con su nombre y dirección
- Su modelo y versión de firmware

### Lo que no verás

- Qué modelos y firmware responden: cambia con cada uno
- No tiene usuario de solo lectura: se usa la contraseña de administrador, y solo para leer
- Por http su inicio de sesión manda la contraseña de administrador sin cifrar: usa https donde el router lo tenga
- El tráfico de internet: no se lee

## Reporta tu modelo

Si tu modelo funciona (o no), cuéntanos con el formulario **Device report** («Reporte de equipo») en GitHub ([.github/ISSUE_TEMPLATE/device_report.yml](../../../.github/ISSUE_TEMPLATE/device_report.yml)). Di la marca, el modelo y la versión del firmware, y qué mostró Tonatiuh. Nunca pegues direcciones IP, direcciones MAC, números de serie ni contraseñas.
