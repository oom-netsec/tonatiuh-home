# Un switch administrable

*English: [../../tutorials/managed-switch.md](../../tutorials/managed-switch.md)*

Un switch administrable (o «inteligente») sabe lo que ningún otro equipo sabe: en qué puerto está conectado cada equipo, cuánto tráfico pasa por cada puerto, los errores y el PoE. Casi todos se leen por **SNMP**.

## 1. Encuentra la guía de tu switch

| Tu switch | Guía |
|---|---|
| Cisco Catalyst con IOS | [Switches IOS](../devices/cisco.md#ios-switches) |
| Cisco Small Business, CBS | [Small Business](../devices/cisco.md#small-business) |
| TP-Link JetStream, Omada (sueltos) | [JetStream](../devices/tp-link.md#jetstream) |
| Netgear inteligentes y administrables | [Switches administrables](../devices/netgear.md#managed-switches) |
| Ubiquiti EdgeSwitch y sueltos | [SNMP](../devices/ubiquiti.md#snmp) |
| D-Link DGS | [D-Link](../devices/other.md#d-link) |
| Zyxel GS, XGS | [Zyxel](../devices/other.md#zyxel) |
| HPE Aruba | [HPE Aruba](../devices/other.md#hpe-aruba) |
| TP-Link Easy Smart, Netgear Plus | [Easy Smart](../devices/tp-link.md#easy-smart), [Plus](../devices/netgear.md#plus): solo por descubrimiento |

## 2. Crea el usuario SNMP de solo lectura

Hazlo en el switch, siguiendo tu guía. En corto ([la configuración común](../devices/other.md#snmp-switches-the-common-setup)):

1. Activa SNMP v3 con un usuario de solo lectura, por ejemplo `tonatiuh-ro`, nivel de seguridad authPriv (SHA o SHA-256, y AES).
2. Solo si el switch no tiene v3: v2c con una comunidad de solo lectura. Viaja en texto claro.
3. Permite SNMP solo desde la dirección de Tonatiuh.

## 3. Agrégalo en Tonatiuh

1. En «Agregar aparato», busca la marca o el modelo de tu switch y elígelo.
2. Presiona **Configurar la conexión**. Escribe la dirección del switch (por ejemplo `192.0.2.2`), la versión (v3 o v2c) y el nombre y las contraseñas del usuario (o la comunidad).
3. Presiona **«Probar conexión»**. Si falla con v3, revisa que la autenticación y la privacidad coincidan con lo que pusiste en el switch.
4. Guarda.

![La pantalla Switch con el enlace, la velocidad y el tráfico de cada puerto](../../img/tutorials/es/managed-switch-ports.png)

En un minuto la pantalla **Switch** muestra cada puerto: enlace, velocidad, tráfico y errores, y qué equipo está detrás. Si el switch tiene PoE, la pantalla **Energía** muestra el estado PoE de cada puerto. Lo que un modelo deja fuera (algunos no publican PoE, temperatura ni LLDP) se dice en su ficha, nunca se muestra como cero.

Un switch no sabe quién está en el Wi-Fi: para eso, mira [puntos de acceso o un controlador Wi-Fi](aps-or-controller.md).

Sigue: [puntos de acceso o un controlador Wi-Fi](aps-or-controller.md).
