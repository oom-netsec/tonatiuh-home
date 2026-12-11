# Ubiquiti

*English: [devices/ubiquiti.md](../../devices/ubiquiti.md)*

Los equipos Ubiquiti se leen de una de dos formas: a través del controlador UniFi Network o, para EdgeSwitch y switches sueltos, por SNMP.

<a id="unifi"></a>
## UniFi

UniFi Network, como aplicación instalada por ti o en una consola UniFi OS (Cloud Key, Dream Machine, UniFi OS Server). Lo lee el conector **unifi** por la API local del controlador. Solo se ha probado la aplicación instalada por ti; las consolas se leen según descripciones públicas y aún no están verificadas.

**Verificado:** en el software del fabricante, hasta donde llega el laboratorio: UniFi Network 10.6.109 (la aplicación, en una VM), Tonatiuh 0.4. El conector entró como administrador de solo lectura por https con la huella fijada y leyó su rol, el sitio default y la información del sistema. Ahí no había nada adoptado, así que los clientes, los APs, los switches y sus puertos todavía no están verificados, ni en un equipo real.

### Crea el usuario de solo lectura

1. Crea un usuario local con el rol «View Only». En UniFi Network, en los ajustes de administradores y usuarios, agrega un administrador `tonatiuh-ro`, limítalo a **acceso local** (no una cuenta de la nube de Ubiquiti), dale el rol **View Only** y ponle `<una contraseña larga y aleatoria>` (ruta de menú todavía sin confirmar en un firmware concreto).
2. Si tienes varios sitios, anota el nombre del sitio que Tonatiuh debe leer.
3. En «Agregar aparato», escribe su dirección y el usuario de solo lectura y presiona «Probar conexión». «Probar conexión» muestra la huella del certificado que vio para que la fijes; sin una huella fijada no se lee nada por https.

### Lo que verás

- Clientes, con su AP o puerto del switch
- Los APs, los switches y sus puertos

### Lo que no verás

- En el laboratorio no había nada adoptado: clientes, APs y switches aún sin verificar en el software del fabricante
- Consolas UniFi OS (Cloud Key, Dream Machine, UniFi OS Server): se leen en /api/auth/login y /proxy/network, según descripciones públicas; aún sin verificar
- Instalaciones de Ubiquiti solo en la nube (sin consola local)

### Lo que encontró el laboratorio

Con UniFi Network Application 10.6.109 (el paquete Debian del propio Ubiquiti) en una VM, un administrador local con el rol de solo lectura entró, y respondieron la información del sistema, la salud del sitio y la lista de clientes. Crear una red fue rechazado (`NoPermission`), y una contraseña equivocada fue rechazada. El laboratorio no tenía aparatos que adoptar, así que no se pudieron mostrar puntos de acceso, switches ni sus clientes.

<a id="snmp"></a>
## SNMP

EdgeSwitch y otros switches Ubiquiti sueltos (ES-…, EdgeSwitch…, USW-…). Los lee el conector genérico **snmp**, con MIB estándar (IF-MIB, BRIDGE y Q-BRIDGE, LLDP, POWER-ETHERNET, ENTITY-SENSOR).

**Verificado:** todavía no en un switch Ubiquiti real. La lectura SNMP genérica se comprobó en el laboratorio contra net-snmp con tablas de switch sembradas, no con el firmware de Ubiquiti.

### Crea el usuario de solo lectura

1. Activa SNMP v3 con un usuario de solo lectura (authPriv). En un EdgeSwitch, los ajustes de SNMP están en la página web o en la CLI: crea un usuario `tonatiuh-ro` con autenticación SHA y cifrado AES, en un grupo o vista que solo pueda leer (ruta de menú todavía sin confirmar en un firmware concreto).
2. Solo si el switch no tiene v3: v2c con una comunidad de solo lectura (viaja en texto claro). Usa una comunidad larga y aleatoria, nunca `public`.
3. Permítelo solo desde la dirección de Tonatiuh.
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
- Adoptado por UniFi: léelo a través del controlador (mira [UniFi](#unifi))
- La potencia PoE por puerto: la MIB estándar solo tiene su estado y su clase

## Reporta tu modelo

Si tu modelo funciona (o no), cuéntanos con el formulario **Device report** («Reporte de equipo») en GitHub ([.github/ISSUE_TEMPLATE/device_report.yml](../../../.github/ISSUE_TEMPLATE/device_report.yml)). Di la marca, el modelo y la versión del firmware, y qué mostró Tonatiuh. Nunca pegues direcciones IP, direcciones MAC, números de serie ni contraseñas.
