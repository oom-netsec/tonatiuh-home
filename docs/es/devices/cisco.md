# Cisco

*English: [devices/cisco.md](../../devices/cisco.md)*

Tonatiuh lee los switches Cisco y el controlador inalámbrico embebido Catalyst 9800 con un usuario de **solo lectura**. Al leer nunca cambia su configuración.

<a id="ios-switches"></a>
## Switches con IOS

Switches Catalyst con IOS o IOS XE (Catalyst, WS-C, C9200, C9300, IE). Los lee el conector **cisco-ios** por SNMPv3.

**Verificado:** todavía no, ni en un switch real ni en el software de Cisco. Nada de lo que sigue promete más que eso.

### Crea el usuario de solo lectura

1. Crea un usuario SNMPv3 con authPriv y una vista de solo lectura. Desde el modo de configuración del switch, con Tonatiuh en 192.0.2.10 como ejemplo (todavía sin confirmar):

   ```text
   ip access-list standard TONATIUH-SNMP
    permit host 192.0.2.10
   snmp-server view TONATIUH-RO iso included
   snmp-server group TONATIUH-RO v3 priv read TONATIUH-RO access TONATIUH-SNMP
   snmp-server user tonatiuh-ro TONATIUH-RO v3 auth sha <una contraseña larga y aleatoria> priv aes 128 <otra contraseña larga y aleatoria>
   ```

   El grupo tiene una vista `read` y ninguna `write`, así que el usuario solo puede leer. La lista de acceso deja usarlo solo desde la dirección de Tonatiuh. Usa SHA para la autenticación y AES 128 para la privacidad, con contraseñas de al menos 8 caracteres: es lo que habla el conector cisco-ios.
2. Solo si el switch no tiene v3: v2c con una comunidad de solo lectura (viaja en texto claro). El conector cisco-ios solo habla SNMPv3, así que un switch con v2c se agrega como switch SNMP genérico (mira [Small Business](#small-business)) y pierdes lo que solo lee el conector de Cisco (los vecinos CDP y los respaldos).
3. En «Agregar aparato», escribe su dirección y el usuario de solo lectura y presiona «Probar».

Los respaldos de la configuración son trabajo de escritura: el ejecutor le pide al switch que copie su configuración a un TFTP de un solo uso, con su propio usuario aparte. El usuario de solo lectura de arriba no puede hacerlo.

### Lo que ves

- Sistema: tiempo encendido, temperatura y CPU
- Cada puerto: enlace, velocidad, tráfico y errores
- Qué MAC está detrás de cada puerto, las VLAN y los vecinos CDP
- PoE por puerto, si el switch lo tiene
- Respaldos de la configuración, cuando los pides

### Lo que no ves

- La configuración guardada solo se ve en los respaldos
- Qué cliente está en Wi-Fi y su señal: un switch no lo sabe

<a id="small-business"></a>
## Small Business

Switches Cisco Small Business y CBS (SG, CBS). Los lee el conector genérico **snmp**, con MIB estándar (IF-MIB, BRIDGE y Q-BRIDGE, LLDP, POWER-ETHERNET, ENTITY-SENSOR).

**Verificado:** todavía no en un switch Cisco real. La lectura SNMP genérica se comprobó en el laboratorio contra net-snmp con tablas de switch sembradas, no con el firmware de Cisco.

### Crea el usuario de solo lectura

1. Activa SNMP v3 con un usuario de solo lectura (authPriv). En la mayoría de los modelos la página web tiene un menú **SNMP**: crea una vista que incluya todo, un grupo con esa vista solo como **Read** (sin Write ni Notify) y nivel de seguridad **Authentication and Privacy**, y luego un usuario `tonatiuh-ro` en ese grupo (ruta de menú todavía sin confirmar en un firmware concreto). Si SNMP está apagado, enciéndelo en los ajustes de servicios (muchas veces **Security → TCP/UDP Services**) (ruta de menú todavía sin confirmar en un firmware concreto).
2. Solo si el switch no tiene v3: v2c con una comunidad de solo lectura (viaja en texto claro). Usa una comunidad larga y aleatoria, nunca `public`.
3. Permítelo solo desde la dirección de Tonatiuh (la lista de acceso de administración, o el equipo permitido de la comunidad o del usuario, según el modelo) (todavía sin confirmar).
4. En «Agregar aparato», escribe su dirección y el usuario de solo lectura y presiona «Probar».

Tonatiuh prueba SHA-1 y SHA-256 para la autenticación y se queda con el que acepte el switch; la privacidad es AES 128. Las dos contraseñas necesitan al menos 8 caracteres. Se pueden agregar hasta 8 switches SNMP.

### Lo que ves

- Sistema: nombre, modelo, tiempo encendido y temperatura si la publica
- Cada puerto: enlace, velocidad, tráfico y errores
- Qué MAC está detrás de cada puerto, y los vecinos LLDP
- PoE por puerto, si el switch lo tiene

### Lo que no ves

- Qué cliente está en Wi-Fi y su señal: un switch no lo sabe
- Lo que cada modelo deja fuera de sus MIB (algunos no publican PoE, temperatura ni LLDP)
- La potencia PoE por puerto: la MIB estándar solo tiene su estado y su clase
- Con v2c la comunidad viaja en texto claro, y Tonatiuh lo dice en el switch

<a id="ewc"></a>
## EWC

El controlador inalámbrico embebido Catalyst 9800 (C9800, EWC, puntos de acceso C91xxAXI que corren el controlador). Lo lee el conector **cisco-ewc** por RESTCONF, con el certificado del controlador fijado por su huella.

**Verificado:** todavía no, ni en un controlador real ni en el software de Cisco.

### Crea el usuario de solo lectura

1. Crea un usuario de solo lectura (privilegio 1) para RESTCONF (todavía sin confirmar):

   ```text
   username tonatiuh-ro privilege 1 secret <una contraseña larga y aleatoria>
   restconf
   ```

   Nunca subas este usuario a privilegio 15. Algunas versiones de IOS XE solo dejan usar RESTCONF con privilegio 15, salvo que NACM le dé lectura a un usuario menor; si «Probar» dice que el acceso fue rechazado, dale a `tonatiuh-ro` una regla de lectura de NACM (todavía sin confirmar).
2. Copia la huella del certificado del controlador (SHA-256). Tu navegador la muestra en los detalles del certificado de la página del controlador o, desde una computadora en la misma red:

   ```bash
   openssl s_client -connect 192.0.2.3:443 </dev/null 2>/dev/null | openssl x509 -noout -fingerprint -sha256
   ```

3. En «Agregar aparato», escribe su dirección y el usuario de solo lectura y presiona «Probar». La dirección de RESTCONF se ve como `https://192.0.2.3/restconf/data/`.

### Lo que ves

- Clientes Wi-Fi: en qué AP, en qué banda y su señal
- Los APs y sus vecinos

### Lo que no ves

- Lo que entra por cable o por otro router

## Reporta tu modelo

Si tu modelo funciona (o no), cuéntanos con el formulario **Device report** («Reporte de equipo») en GitHub ([.github/ISSUE_TEMPLATE/device_report.yml](../../../.github/ISSUE_TEMPLATE/device_report.yml)). Di la marca, el modelo y la versión del firmware, y qué mostró Tonatiuh. Nunca pegues direcciones IP, direcciones MAC, números de serie ni contraseñas.
