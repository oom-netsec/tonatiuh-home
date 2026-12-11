# Cámaras

*English: [../../devices/cameras.md](../../devices/cameras.md)*

Tonatiuh muestra el video en vivo de tus cámaras en **Cámaras**. Solo mira:

- Nunca mueve una cámara, ni le cambia ajustes, ni le crea o cambia usuarios, ni la reinicia ni la actualiza.
- Solo habla con la dirección privada de la cámara en tu red de casa, en sus puertos de video.
- La contraseña de la cámara se escribe una vez, en su ficha de Tonatiuh. Se guarda cifrada, no va a ningún otro lado y no se vuelve a mostrar.
- Antes de agregar una cámara ONVIF (Hikvision incluida) o una cámara RTSP simple puedes probarla: Tonatiuh la lee una vez con una contraseña escrita solo para la prueba, que no se guarda. Las cámaras Tapo y los DVR Dahua todavía no se pueden probar antes de agregarlos en la app; eso llega pronto a la app.
- El video está apagado hasta que tocas una cámara o **Encender todas**, para cuidar la red y el servidor.

Hoy Tonatiuh elige el flujo de menor resolución de cada cámara (por ejemplo `stream2` en Tapo o el subtipo 1 en Dahua). Cuál flujo conviene por omisión todavía no se ha revisado con una cámara en una casa real.

**Verificado:** ninguna de las cámaras del catálogo está verificada todavía. «Agregar aparato» las muestra como «Sin verificar todavía».

<a id="tapo"></a>
## Tapo

Cámaras TP-Link Tapo (modelos Tapo C100 a C599, con o sin letras después del número). Tonatiuh las lee con el conector **tapo**, por RTSP.

**Crea la cuenta de cámara.** Las Tapo tienen una cuenta aparte solo para su video; no es tu TP-Link ID.

1. En la app Tapo, toca la cámara para abrir su **«Vista en Directo»** y toca el ícono de arriba a la derecha para abrir **«Ajustes del Dispositivo»** (según la documentación de TP-Link para la app Tapo y las cámaras Tapo, FAQ actualizada en febrero de 2020).
2. Toca **«Ajustes Avanzados»** y luego **«Cuenta de la Cámara»**, acepta el aviso y crea un usuario y una contraseña (`<una contraseña larga y aleatoria>`), cada uno de 6 a 32 caracteres (según la documentación de TP-Link para la app Tapo y las cámaras Tapo, FAQ actualizada en febrero de 2020).
3. En Tonatiuh, agrega la cámara con esa cuenta.

Esta cuenta puede ver el video. Tapo no ofrece un nivel más bajo (todavía sin confirmar), y Tonatiuh solo la usa para mirar.

| Lo que verás | Lo que no |
|---|---|
| El video en vivo, por RTSP | La versión (habría que abrirle sesión) |
| Si responde | |

<a id="dahua"></a>
## Dahua

DVR y NVR Dahua (modelos como DH-…, XVR…, NVR…, HCVR…). Tonatiuh los lee con el conector **dahua**, por RTSP, canales 1 a 32.

**Crea un usuario solo con vista en vivo.**

1. En la página web del DVR (o en su pantalla), abre las cuentas de usuario (ruta de menú todavía sin confirmar en un firmware concreto).
2. Crea un usuario, por ejemplo `tonatiuh-ro`, con una contraseña larga y aleatoria.
3. Dale solo **vista en vivo** de los canales que quieras ver. Deja sin marcar reproducción, ajustes, PTZ y todo lo demás (ruta de menú todavía sin confirmar en un firmware concreto).
4. En Tonatiuh, agrega el DVR con ese usuario.

| Lo que verás | Lo que no |
|---|---|
| El video en vivo de los canales 1 a 32, por RTSP | La versión (nadie ha visto lo que responde) |

<a id="hikvision"></a>
## Hikvision

Cámaras y NVR Hikvision (modelos DS-…). Tonatiuh las lee con el conector **onvif**, así que también aplica la sección [ONVIF](#onvif).

**Activa ONVIF y crea un usuario ONVIF.**

1. En la página web de la cámara, entra a **Configuration → Network → Advanced Settings → Integration Protocol** (ruta de menú todavía sin confirmar en un firmware concreto). Las interfaces web recientes lo ponen en **Maintenance → System Service → ONVIF** (ruta de menú todavía sin confirmar en un firmware concreto). Puede que los firmwares anteriores no tengan usuarios ONVIF aparte, y que ONVIF use el usuario y la contraseña de la propia cámara (todavía sin confirmar).
2. Activa **ONVIF** (Open Network Video Interface).
3. Agrega un usuario ONVIF, por ejemplo `tonatiuh-ro`, con el nivel **«Media user»**. Puede ver el video en vivo y leer los ajustes de la cámara, pero no cambiarlos (todavía sin confirmar).
4. En Tonatiuh, agrega la cámara con ese usuario.

| Lo que verás | Lo que no |
|---|---|
| El video en vivo, por ONVIF | Los eventos de movimiento (pedirlos crea una suscripción en la cámara) |

<a id="onvif"></a>
## ONVIF

Cualquier cámara con **ONVIF Profile S**. Tonatiuh la lee con el conector **onvif**. El descubrimiento encuentra solo las cámaras ONVIF de tu red (WS-Discovery, a lo más una pregunta por minuto) y solo las propone: nada se agrega hasta que tú lo agregas.

**Crea un usuario ONVIF** con el nivel más bajo que muestre video (suele llamarse *user*, *viewer* o *media user*) (todavía sin confirmar) y agrega la cámara en Tonatiuh con ese usuario.

A una cámara ONVIF Tonatiuh solo le pide: su fecha y hora, su fabricante, modelo y versión, dónde está su servicio de medios, sus perfiles y la dirección de video de un perfil. Nunca toca PTZ, ajustes de imagen, grabaciones, eventos ni usuarios.

| Lo que verás | Lo que no |
|---|---|
| La cámara, encontrada por WS-Discovery | Los eventos de movimiento (pedirlos crea una suscripción en la cámara) |
| Su modelo, versión y video en vivo | Mover la cámara, el audio y los ajustes: no se tocan |

Sin revisar todavía con una cámara real: si cada cámara pide el resumen WS-Security, el resumen HTTP o los dos.

<a id="rtsp"></a>
## RTSP

Cualquier cámara que dé una dirección de video RTSP. Tonatiuh la lee con el conector **rtsp**. Al probar, solo le pregunta qué ofrece (RTSP `OPTIONS` y `DESCRIBE`); nunca le graba nada.

1. Busca la dirección RTSP de la cámara en su manual. Se ve como `rtsp://192.0.2.20:554/<ruta del manual>`.
2. Si la cámara te deja, crea un usuario que solo pueda ver y úsalo.
3. Agrega la cámara en Tonatiuh con esa dirección.

| Lo que verás | Lo que no |
|---|---|
| El video en vivo | Modelo y versión (RTSP no lo dice) |

## Reporta tu modelo

Si tu cámara funciona (o no), cuéntanos con el formulario **«Reporte de equipo»** en GitHub ([.github/ISSUE_TEMPLATE/device_report.yml](../../../.github/ISSUE_TEMPLATE/device_report.yml)). Di la marca, el modelo, la versión del firmware y lo que mostró Tonatiuh. **Nunca pegues direcciones IP, MAC, números de serie, contraseñas ni direcciones de video.**
