# Contrato

La frontera entre backend y frontend. **Nadie inventa endpoints**: se propone un PR aquí y lo revisa el arquitecto.

| Archivo | Qué es |
|---|---|
| `openapi.yaml` | Rutas `/api/v1`, esquemas, `x-roles` (quién puede) y `x-pin` (además pide PIN en `X-Pin`) |
| `eventos.yaml` | Mensajes en vivo de `GET /eventos` (SSE) |
| `acciones.yaml` | Lo único que puede cambiar en la red. Lista cerrada |
| `conectores.yaml` | Todo lo que Tonatiuh lee, descubre o escribe, por conector. Lista cerrada, compilada dentro |
| `agentes.yaml` | El protocolo de los agentes de las PCs por MQTT |
| `camaras.yaml` | Lo único que se le pide a una cámara (ONVIF y RTSP). Lista cerrada |
| `textos/` | Lo que dice el servidor por clave (`es.yaml`, `en.yaml`) y los vocabularios que se traducen por su valor (`valores.yaml`) |
| `plantillas.yaml` | Plantillas de puerto: renglones, cómo se pone cada uno y qué se prohíbe. Lista cerrada |
| `bloqueos.yaml` | Lo único que se le escribe al controlador Wi-Fi. Lista cerrada; apagado hasta configurarlo |
| `ejemplos/` | Datos inventados: IP de documentación (`192.0.2.0/24`, `198.51.100.0/24`, `203.0.113.0/24`) y MAC `00:00:5e:00:53:xx`. El simulador del frontend los sirve |

En `release/contrato` (Node): `npm ci`, `npm test` (reglas), `npm run generar` (¿compila en Go y TypeScript?), `npm run simular`
(API falsa en :4010; usuarios `admin` y `lector`, cualquier contraseña).

Antes de la 1.0, cualquier cambio sube la versión menor y se anota aquí. Desde la 1.0: compatible, menor; si rompe, mayor.

## 0.1 (2026-12-04)

Primera versión del producto. Rompe con lo anterior sin migración: no hay instalaciones previas.

**Sale**
- GitHub: `GET /equipos/github`, el esquema `Github`, el conector `github` y sus textos.

**Cambia**
- El informe del proveedor de internet: `GET /operacion/proveedor`, `Proveedor` y `ProveedorPeriodo`, con `porProveedor`;
  en el reporte mensual, las caídas son `de: proveedor | casa | no_se_sabe`. `Proveedor.nombre` es el que puso el usuario, o nulo.
- El conector `pi` pasa a `host`: cualquier Linux. `GET /operacion/host` responde `SaludHost`, con `esRaspberry`.
  Voltaje y freno (`bajoVoltaje*`, `frenada*`) solo vienen en una Raspberry Pi; si no vienen, no se saben. Ya no hay `voltajeConocido` ni `frenoConocido`.
  `temperatura` puede ser nula: hay máquinas (y VMs) que no la publican.
- `Conector.descubre` es una lista (`[]` = no descubre).
- `onvif` ya no descubre ni tiene `wsd.carpeta`: lo que contesta WS-Discovery llega del `descubridor` al conector `descubrimiento`.

**Nuevo: primer arranque** (público, sin sesión)
- `GET /primer-arranque` → `{pendiente, huellaCA}`. `huellaCA` es el SHA-256 del certificado de la CA local (DER), 64 caracteres hexadecimales en minúscula; la interfaz la agrupa para leerla.
- `POST /primer-arranque/reclamar` `{codigo}` → `{ficha, vence}`.
  - El código es de 8 caracteres, de un uso; lo imprime el instalador y lo repite `tonatiuh estado`. Vence a las 24 h.
  - 5 fallos seguidos bloquean 15 minutos para todos: 429 con `Retry-After` (segundos) y el texto `error.primer_arranque.tope`.
    Si alguien lo provoca, el dueño espera o crea la cuenta con `tonatiuh` en la CLI (`nucleo -crear-admin`).
  - Código malo, 401 `error.primer_arranque.codigo`; vencido, 401 `error.primer_arranque.vencido`.
  - La ficha es opaca, de un uso, y vence a los 30 minutos.
- `POST /primer-arranque/terminar` `{ficha, admin: {usuario, contrasena ≥ 12}, pin (6 a 8 dígitos), idioma? (es), velocidad? (true), proveedor?, casa?}` → 204.
  - Crea la primera cuenta admin, fija el PIN en el ejecutor, guarda el idioma, el proveedor y el nombre de la casa, y enciende o no `velocidad`.
  - Ficha mala o vencida, 401 `error.primer_arranque.ficha`. Sin ejecutor, 503 y la ficha sigue valiendo.
- Terminado, las tres contestan 404 `error.primer_arranque.hecho`, salvo `GET`, que dice `pendiente: false`.

**PIN del primer arranque** (interno, fuera de `openapi.yaml`)
- El núcleo lo pide al ejecutor por su socket Unix, firmado como todo lo demás (`internal/firma`): `POST /pin/fijar` `{pin}` → 204.
- El ejecutor lo hashea (`pbkdf2_sha256`, como siempre), lo escribe en su archivo del PIN con permisos 0600 y lo empieza a usar sin reiniciar.
- Solo si no hay PIN: con uno ya puesto, 409. El PIN nunca se guarda ni se registra en el núcleo.

**Nuevo: «En tu red»**
- `GET /red/observados` → `[Observado]`: `{ip, mac, fabricante, nombreSugerido, vistoUltimo, conectado, enInventario}`. Lo ven admin, lector y pared, como por aprobar.
- `POST /equipos/por-aprobar/todos` → `{aprobados}`. Solo admin, sin PIN. Cada uno entra con su `nombreSugerido` (o su MAC), que luego se edita.

**Nuevo conector: `descubrimiento`**
- Fuentes `observados` y `camaras`; descubre `[macs, ws-discovery]`; `como: propio`; tope 512 KB y 60 s.
- Lo alimenta el contenedor `descubridor` (ARP, mDNS, SSDP y WS-Discovery) por un socket Unix (`descubridor.socket`).
- Lo que encuentra se propone: las MAC a por aprobar y a «En tu red», las cámaras a `GET /camaras/descubiertas`.

**Reglas de `conectores.yaml`**
- Encendidos de fábrica, sin bloque: `descubrimiento`, `host`, `sondas` e `internet`.
- `velocidad`, según el primer arranque, porque sale a internet. Ningún otro sale a internet sin su bloque.

**Versiones:** el contrato y cada conector en `0.1.0`.

**Ajustes al implementar (Task 3)**
- `GET /primer-arranque` puede dar 503 `error.sin_datos.ca` mientras la puerta no haya generado la CA local.
- Textos nuevos: `error.pin.formato`, `error.pin.puesto` (los da `POST /pin/fijar` del ejecutor) y `error.sin_datos.ca`.
- `sondas` e `internet`: su bloque pasa a opcional (`'si?'`), por ser de fábrica; en la configuración del recolector, `false` los apaga.
- Fuera los nombres de la casa en los textos y las descripciones: el TP-Link y el switch se llaman solo así, sin cuarto ni modelo; las descripciones ya no citan versiones 1.x. La clave del lugar «Wi-Fi del TP-Link» pasa a `lugar.wifi_tplink`.
- `descubrimiento` también toma `wsd.carpeta` (la carpeta compartida con el descubridor para WS-Discovery). Texto nuevo `lugar.red` («en la red»).
- `plantillas.yaml`: `prohibidos` viene vacío; los puertos de cada casa van en `protegidos.json`.
- `agentes.yaml`: sin referencias a la casa; TLS con la CA propia del broker, que genera el núcleo.
- `GET /red/observados` ya no lo ve la pared, solo admin y lector: trae las IP y MAC de toda la red.
- `host`: una Raspberry Pi se reconoce por el hwmon `rpi_volt` o por `get_throttled` (en el contenedor no se ve `/proc/device-tree`). Con un kernel nuevo solo se sabe el bajo voltaje de ahora; el freno y la historia del voltaje quedan ausentes y en `noSabe`.
- Primer arranque: `pendiente` es true mientras falte la cuenta admin o el PIN. Si hay admin y el ejecutor no tiene PIN, el núcleo reabre el asistente con un código nuevo (en `primer-arranque.txt`); al terminar solo se fija el PIN y no se crea otra cuenta. Sin PIN, el ejecutor rechaza toda escritura.
