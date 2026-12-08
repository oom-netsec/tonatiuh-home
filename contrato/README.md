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

## 0.3 (2026-12-08)

English is the product's canonical language; Spanish is a translation. Phase 1 (this version) changes defaults and references only; renaming the code, the API and the contract to English is phase 2 (0.4).

**Changes**
- Every language default is now `en`: `TerminarPrimerArranque.idioma`, the `idioma` parameter of `exportarPlanos`, `exportarPlano` and `guias`, and the preferences of a new account.
- `textos/en.yaml` is the canonical text catalog and the reference for the contract tests; `es.yaml` must have exactly the same keys, placeholders and plural forms (checked both ways). `es.yaml` still holds each key's data types until phase 2.

- Import (`simularImportacion`, `importar`): besides the 8 MB limit, a list or an object with more than 5000 items, more than 300 000 values in all, or nesting deeper than 64 is rejected before decoding it: 400 `error.importar.demasiados` (audit 0.3 N1).

**Version:** the contract is at `0.3.0`.

## 0.2 (2026-12-07)

Agregar aparato (lado de lectura) y Pared con el plano de cada casa. Lo del ejecutor (escrituras) no cambia: se sigue configurando con archivos.

**Nuevo: agregar aparato**
- `GET /conectores/tipos` → `[TipoConector]`: de cada conector de lectura, sus campos (`nombre`, `tipo`, `opcional`) y sus secretos (`nombre`, `opcional`), sacados de `conectores.yaml`; además `deFabrica`, `saleAInternet`, `reconoce`, `tope` y `noSabe`.
  - Los campos de la instalación no salen: los de tipo `ruta`, `go2rtc` y `syslog.escucha`, que pone el instalador.
  - Cada campo y cada secreto trae `etiqueta`, lo que se enseña en español, y su texto en `textos.etiqueta`: `conector.campo.<nombre con _ y en minúsculas>` y `conector.secreto.<nombre en minúsculas>`. `nombre` es la clave técnica del bloque (`impresora.url`) y nunca se traduce.
- `GET /conectores/bloques` → `[BloqueConector]`: los bloques puestos con sus campos; de cada secreto solo si está puesto (`true`/`false`), nunca su valor.
- `PUT /conectores/{conector}/bloque` `{campos, secretos?}` → `BloqueConector`.
  - Los campos se validan contra su tipo; uno de más: 400 `error.conector.de_mas`; uno mal: 400 `error.conector.campo`.
  - Por secreto: si no viene, se queda como está (el asistente cambia los campos sin volver a pedir contraseñas); `null` lo quita; un texto lo reemplaza (se guarda cifrado).
  - Queda en la bitácora sin valores. El recolector rearma solo ese conector.
- `DELETE /conectores/{conector}/bloque` → 204: el conector se apaga, o vuelve a lo de fábrica si es de fábrica.
- `POST /conectores/{conector}/probar` `{campos, secretos?}` → `PruebaConector {ok, duracionMs, leido: [{fuente, conteo, version}], error}`.
  - Una sola lectura con el bloque propuesto, sin guardarlo, con tope de 30 s (`error.conector.prueba_tiempo`) y el tope de lectura del conector. Los secretos que no vienen se toman de lo guardado. Nunca devuelve secretos.
  - Una prueba a la vez: 429 `error.conector.prueba_ocupada`.
- Todo esto es solo admin y sin PIN: no escribe en ningún aparato. Un conector que no existe o que es solo del ejecutor: 404 `error.conector.no_existe`.
- `Conector` (en `GET /ajustes/conectores`) trae `rearme {estado: al_dia | pendiente | fallo, cambiado, armado, error}`.

**Nuevo: Pared**
- `POST /casa/pisos/importar` `[Piso]` → `[Piso]`: la geometría de la casa en el formato de `GET /casa/pisos` (el que ya existe). Reemplaza los pisos; los equipos de un piso que ya no viene se quedan sin lugar; los fondos de los pisos que siguen se conservan. Mal: 400 `error.plano.pisos`.
- `PUT /casa/pisos/{piso}/fondo` (la imagen, `application/octet-stream`) → `FondoPiso {tipo, bytes, ancho, alto, cambiado}`.
  - El tipo se reconoce por el contenido: PNG, JPEG o SVG; hasta 2 MB.
  - Se guarda saneada: sin metadatos; un SVG sin scripts, manejadores de eventos, `foreignObject` ni referencias externas.
  - Errores: `error.plano.fondo_grande`, `error.plano.fondo_tipo` y `error.plano.fondo_ilegible`.
- `GET /casa/pisos/{piso}/fondo` → la imagen saneada (admin, lector y pared); sin fondo, 404 `error.plano.sin_fondo`. `DELETE` lo quita.
- `GET /casa/pisos/{piso}/fondo` sirve un SVG con `Content-Type: image/svg+xml`, `Content-Security-Policy: sandbox; default-src 'none'; style-src 'unsafe-inline'` y `X-Content-Type-Options: nosniff`, además del saneado: abierto directo en el navegador, no ejecuta nada.
- Pared desde cero:
  - `POST /casa/pisos` `PisoNuevo {titulo, orden?, anchoCm, fondoCm}` → 201 `Piso`: un piso vacío, sin cuartos ni muros. El id lo pone el núcleo.
  - `PUT /casa/pisos/{piso}` (el mismo cuerpo) cambia nombre, orden o medidas; sus cuartos, muros y fondo se quedan.
  - `DELETE /casa/pisos/{piso}` lo quita con su fondo; sus equipos se quedan sin lugar.
  - Hasta 8 pisos (`error.plano.demasiados_pisos`); uno que no existe: 404 `error.plano.piso_no_existe`.
- `Piso` trae `anchoCm` y `fondoCm`, las medidas que estiran la imagen de fondo; los cuartos dibujados van encima y son opcionales. Nulas en un piso de antes: salen de sus muros.
- `Piso` trae `fondo` (opcional; nulo, sin fondo).
- La posición de cada equipo es la de siempre: `PUT /equipos/{equipo}/lugar` con su `piso`, `x` e `y`.

**`conectores.yaml`**
- Versión 0.2.0. Regla nueva: los bloques de lectura los escribe el núcleo en `ajustes/conectores.json` (y sus secretos, cifrados, en su almacén); el recolector rearma solo el conector que cambió. Los del ejecutor siguen en sus archivos.

**Ajustes al implementar (0.2)**
- `CampoConector` y cada secreto de `TipoConector` traen `etiqueta` (en español); `textos.etiqueta`, porque `nombre` es la clave técnica y nunca se traduce.
- `Fuente` trae `nota` (opcional). Sondas sin equipos en el inventario mide la puerta de enlace de la ruta por defecto (`fuente.sondas.puerta`); sin ella, está ok con «nada que medir» (`fuente.sondas.nada`), nunca «no se sabe».
- La puerta de enlace que mide sondas (sin equipos que vigilar) tiene sus métricas, `net.puerta.latencia` y `net.puerta.perdida`, como cualquier objetivo. Si no contesta, `Resumen` la cuenta en `problemas` y su estado es `caido`; la fuente sigue ok mientras la lectura funcione.
- Probar con otro destino (los campos de tipo ip, url, direccion o lista distintos de los del bloque guardado) no usa los secretos guardados: los obligatorios van en el cuerpo, o 400 `error.conector.otro_destino`. Así una prueba no puede mandar las contraseñas guardadas a otro equipo.
- `PisoExportado` trae `anchoCm` y `fondoCm`, opcionales. El fondo (la imagen) no viaja en el archivo: exportar nunca falla por él, y al importar un piso que ya existe conserva su fondo y, si el archivo no trae medidas, las suyas.

**Versión:** el contrato en `0.2.0`.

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
