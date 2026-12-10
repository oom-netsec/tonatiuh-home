# TP-Link

*English: [devices/tp-link.md](../../devices/tp-link.md)*

TP-Link hace varias familias que Tonatiuh trata de forma muy distinta: unas las lee y otras solo las puede ver en la red. Las cámaras Tapo tienen su propia guía en [cameras.md](cameras.md#tapo).

<a id="archer"></a>
## Archer

Routers Archer, leídos por el conector **tplink** a través de la página web del propio router. Solo se conoce la página del Archer AXE75 (AXE5400).

**Verificado:** todavía no.

### Prepáralo

El router no tiene usuario de solo lectura, así que la opción con menos privilegios es la contraseña de administrador, usada solo para leer. Tonatiuh nunca cambia un ajuste con ella; la guarda cifrada en su almacén.

1. Ten a la mano la contraseña de la página del router.
2. En «Agregar aparato», escribe su dirección y la contraseña de administrador y presiona «Probar conexión». La contraseña se usa solo para leer. Deja el usuario vacío para usar `admin`; la dirección se ve como `http://192.0.2.7`.

El router admite una sola sesión de administrador a la vez. Si estás dentro de su página cuando le toca a Tonatiuh, Tonatiuh se salta esa vuelta y no te saca. Lee cada 15 minutos.

### Lo que ves

- Equipos conectados, por banda, con su nombre y dirección
- La WAN del router y su tráfico

### Lo que no ves

- Otros modelos Archer: solo se conoce la página del AXE75
- No tiene usuario de solo lectura: se usa la contraseña de administrador, y solo para leer
- La señal de cada cliente (este firmware no la reporta)
- Lo que pasa entre una lectura y la siguiente

<a id="jetstream"></a>
## JetStream

Switches JetStream y Omada usados solos (T…G, TL-SG2, TL-SG3, TL-SX, SG2, SG3). Los lee el conector genérico **snmp**, con MIB estándar (IF-MIB, BRIDGE y Q-BRIDGE, LLDP, POWER-ETHERNET, ENTITY-SENSOR).

**Verificado:** todavía no en un switch TP-Link real. La lectura SNMP genérica se comprobó en el laboratorio contra net-snmp con tablas de switch sembradas, no con el firmware de TP-Link.

### Crea el usuario de solo lectura

1. Activa SNMP v3 con un usuario de solo lectura (authPriv). En la página web, enciende SNMP y crea una vista que incluya todo (**SNMP View Config**) en **MAINTENANCE → SNMP → Global Config**; luego un grupo en **MAINTENANCE → SNMP → SNMP v3 → SNMP Group** con esa vista como **Read View**, sin Write View y nivel de seguridad **AuthPriv**; y luego un usuario `tonatiuh-ro` en ese grupo en **SNMP v3 → SNMP User** (según la documentación de TP-Link para la guía «Configuring SNMP & RMON», modelos T1500G a T2600G). Esa guía solo trae DES para la privacidad: en esos modelos, crea el usuario v3 con DES.
2. Solo si el switch no tiene v3: v2c con una comunidad de solo lectura (viaja en texto claro). Usa una comunidad larga y aleatoria, nunca `public`.
3. Permítelo solo desde la dirección de Tonatiuh: en **SECURITY → Access Security → Access Control**, elige **IP-based** y agrega la dirección de Tonatiuh con máscara 255.255.255.255 e interfaz de acceso **SNMP** (según la documentación de TP-Link para la guía «Configuring Access Security», modelos T1500G a T2600G). Después solo las direcciones que agregues llegan al switch, así que agrega también tu propia computadora para **HTTP**/**HTTPS** antes de encenderlo.
4. En «Agregar aparato», escribe su dirección y el usuario de solo lectura y presiona «Probar conexión». Si el usuario v3 del switch usa DES, pon ahí su privacidad de v3 en **des**.

Tonatiuh prueba SHA-1 y SHA-256 para la autenticación y se queda con el que acepte el switch. La privacidad es AES 128, salvo que pongas **des** para ese switch; Tonatiuh nunca cae a DES por su cuenta. DES es débil, pero mejor que el texto claro de v2c, y Tonatiuh lo dice en ese aparato. Las dos contraseñas necesitan al menos 8 caracteres. Se pueden agregar hasta 8 switches SNMP.

### Lo que ves

- Sistema: nombre, modelo, tiempo encendido y temperatura si la publica
- Cada puerto: enlace, velocidad, tráfico y errores
- Qué MAC está detrás de cada puerto, y los vecinos LLDP
- PoE por puerto, si el switch lo tiene

### Lo que no ves

- Qué cliente está en Wi-Fi y su señal: un switch no lo sabe
- Lo que cada modelo deja fuera de sus MIB (algunos no publican PoE, temperatura ni LLDP)
- Adoptado por un controlador Omada: léelo a través del controlador (mira [Omada](#omada))
- La potencia PoE por puerto: la MIB estándar solo tiene su estado y su clase

<a id="omada"></a>
## Omada

El controlador Omada: el controlador de software, un controlador de hardware OC o un gateway con el controlador adentro. Lo lee el conector **omada** por la Open API del controlador, con credenciales de cliente.

**Verificado:** en el software del fabricante, hasta donde llega el laboratorio: Omada Network Application 6.3.0.112 (en una VM), Tonatiuh 0.4. El conector lo leyó por https con la huella fijada, con un cliente de la Open API en el rol Viewer integrado: el token y el sitio. Ahí no había nada adoptado, así que los clientes y los aparatos todavía no están verificados, ni en un equipo real.

### Crea el acceso de solo lectura

1. En el controlador, crea una credencial de la Open API con credenciales de cliente y el rol Viewer. En **Global View**, ve a **Settings → Platform Integration → Open API** y haz clic en **Add New Credential**: modo **Client**, rol **Viewer** y, en **Site Privileges**, solo los sitios que quieres que Tonatiuh lea (según la documentación de TP-Link para Omada Controller 6.4 y posteriores).
2. Anota el **Client Secret** enseguida: se muestra una sola vez, en la ventana que aparece al crear la credencial, y no se puede volver a ver. Luego haz clic en **View** bajo **Action** de la credencial para ver el **Client ID** y el **Omada ID** del controlador (según la documentación de TP-Link para Omada Controller 6.4 y posteriores). Guarda el secreto como una contraseña.
3. En «Agregar aparato», escribe su dirección (por ejemplo `https://192.0.2.10:8043`), el Omada ID, el Client ID y el Client Secret, deja vacía la huella y presiona «Probar conexión».
4. El primer «Probar conexión» no lee nada: muestra la huella (SHA-256) del certificado que presentó el controlador. Compárala con el certificado del controlador en tu navegador, pégala en el campo de la huella y presiona «Probar conexión» otra vez. Desde entonces Tonatiuh solo habla con un controlador con ese certificado; si el certificado cambia, deja de leer hasta que fijes el nuevo.

Estos pasos siguen la documentación de TP-Link para Omada Controller 6.4 y posteriores; el laboratorio corrió Omada Network Application 6.3.0.112, así que en versiones anteriores los nombres de los menús pueden cambiar un poco.

### Lo que verás

- Clientes, con su AP o puerto y su señal
- Los APs, switches y gateways que maneja el controlador

### Lo que no verás

- El rol Viewer conserva una escritura: «statics», su propia vista de estadísticas
- Clientes y radios Wi-Fi: aún sin verificar en el software del fabricante (en el laboratorio no había nada adoptado: un controlador solo conoce los clientes de los APs que administra)

### Lo que encontró el laboratorio

Con Omada Network Application 6.3.0.112, en una VM: un cliente de Open API con el rol Viewer de fábrica obtuvo su token, y respondieron la lista de sitios y la de clientes; crear un sitio fue rechazado (sin permiso); un secreto equivocado fue rechazado. El laboratorio no tenía aparatos que adoptar, así que no se pudieron mostrar puntos de acceso, switches ni sus clientes. El rol Viewer de TP-Link conserva una escritura, su propia vista de estadísticas (`statics`); no hay un rol de fábrica más estrecho.

<a id="easy-smart"></a>
## Easy Smart

Switches Easy Smart (TL-SG1…E, TL-SG1…PE). Tonatiuh solo los ve por **descubrimiento**.

No tienen SNMP, y su utilidad de configuración no es una interfaz que Tonatiuh pueda leer, así que no hay forma de entrar solo a leer.

### Prepáralo

1. Nada que configurar: conéctalo a tu red y Tonatiuh lo encuentra.

### Lo que ves

- Aparece en «En tu red»: dirección, MAC, fabricante y su nombre si lo anuncia
- Si responde, y desde cuándo

### Lo que no ves

- Sus puertos y tráfico: no tiene SNMP y su utilidad no es una interfaz que Tonatiuh pueda leer
- El descubrimiento solo mira la subred de la ruta por defecto (hasta 1024 direcciones)

<a id="deco"></a>
## Deco

Unidades de malla Deco. Tonatiuh solo las ve por **descubrimiento**.

Deco solo se maneja desde la app en la nube de TP-Link; no tiene una interfaz local que Tonatiuh pueda leer.

### Prepáralo

1. Nada que configurar: conéctalo a tu red y Tonatiuh lo encuentra.

### Lo que ves

- Aparece en «En tu red»: dirección, MAC, fabricante y su nombre si lo anuncia
- Si responde, y desde cuándo

### Lo que no ves

- Sus clientes, puertos y tráfico: solo tiene app en la nube, sin interfaz local que Tonatiuh pueda leer

## Reporta tu modelo

Si tu modelo funciona (o no), cuéntanos con el formulario **Device report** («Reporte de equipo») en GitHub ([.github/ISSUE_TEMPLATE/device_report.yml](../../../.github/ISSUE_TEMPLATE/device_report.yml)). Di la marca, el modelo y la versión del firmware, y qué mostró Tonatiuh. Nunca pegues direcciones IP, direcciones MAC, números de serie ni contraseñas.
