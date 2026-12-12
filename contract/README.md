# Contract

The boundary between backend and frontend. **Nobody invents endpoints**: propose a PR here and the architect reviews it.

| File | What it is |
|---|---|
| `openapi.yaml` | `/api/v1` routes, schemas, `x-roles` (who may) and `x-pin` (also requires the PIN in `X-Pin`) |
| `events.yaml` | Live messages of `GET /events` (SSE) |
| `actions.yaml` | The only things that can change on the network. Closed list |
| `connectors.yaml` | Everything Tonatiuh reads, discovers or writes, per connector. Closed list, compiled in |
| `device-models.yaml` | Test vectors of the catalog: a typed model and the entry it must show first; the backend's `devices.Matches` and the web app's finder are both checked against them |
| `devices.yaml` | Supported devices per brand and family: connector, what is seen and what is not, verification level, guide and steps. «Add device» searches it (`GET /connectors/devices`) |
| `agents.yaml` | The protocol of the PC agents over MQTT |
| `cameras.yaml` | The only things asked of a camera (ONVIF and RTSP). Closed list |
| `texts/` | What the server says, by key (`es.yaml`, `en.yaml`), and the vocabularies translated by their value (`values.yaml`) |
| `templates.yaml` | Port templates: lines, how each one is set and what is forbidden. Closed list |
| `blocks.yaml` | The only thing written to the Wi-Fi controller. Closed list; off until configured |
| `examples/` | Made-up data: documentation IPs (`192.0.2.0/24`, `198.51.100.0/24`, `203.0.113.0/24`) and MAC `00:00:5e:00:53:xx`. The frontend simulator serves them |

In `release/contract` (Node): `npm ci`, `npm test` (rules), `npm run generate` (does it compile in Go and TypeScript?), `npm run simulate`
(fake API on :4010; users `admin` and `viewer`, any password).

Before 1.0, any change bumps the minor version and is noted here. From 1.0 on: compatible, minor; breaking, major.

## 0.5 (unreleased)

- `About.siteBase` (optional): the docs site (GitHub Pages) of the running release, `https://<owner, lower-cased>.github.io/<repo>/v<version>/`, derived from the repository. Missing when the build is not a published release (x.y.z, no -rc) or its repository is not on github.com; `docsBase` keeps its meaning.

## 0.4 (unreleased)

Everything renamed to English (contract, API, keys); see `docs/glossary.md`. Breaking change.

- New: `devices.yaml`, the supported-device catalog, and `GET /connectors/devices` → `[SupportedDevice]` (admin, viewer, wall; read only). `verified` is missing until a device was tested; `available: false` marks a phase-B connector that is not compiled in yet (`upcoming`). Texts: `device.<id>.sees|misses|steps.<i>`.
- Phase B connectors (snmp, openwrt, mikrotik, unifi, omada, opnsense, tr064, netgear) are all compiled in; `upcoming` is empty. snmp delivers more switches (`SwitchData`); the other seven deliver `NetworkData`, listed by `GET /network/controllers` → `[ControllerReading]` (its `error` is the public text outside the admin). `Port.neighbor` carries `via: cdp | lldp` (a reading saved before 0.4 is CDP).
- Audit 0.4: a list field's `ConnectorField.items` (`ConnectorItems`) says each element's fields and its per-element secrets (`SNMP_{KEY}_USER`…), so a form can ask for them. `Switch` gains `name`, `model` and `description` (snmp: sysName, ENTITY chassis model, sysDescr); `NetworkData` gains `gateways` (omada). `CameraTest.type` adds `tapo` and `dahua` (with `channel`). `About.docsBase` and `deviceReportUrl` carry a strict pattern and are left out for a bad repository. A brand's catalog families no longer overlap, so the first match is the model's family. `events.yaml` 1.6.1: the resume object is `all`, the timeline's is `line`.
- agent connector: `computer.broker` stays optional and defaults to `mosquitto:1883`, the broker the installer sets up.
- `About` carries `docsBase` (the guides of the running version: `v<version>/`, or `main/` for a build that is not a release) and `deviceReportUrl`: the web app holds no outside addresses.

## 0.3 (2026-12-08)

English is the product's canonical language; Spanish is a translation. Phase 1 (this version) changes defaults and references only; renaming the code, the API and the contract to English is phase 2 (0.4).

**Changes**
- Every language default is now `en`: `TerminarPrimerArranque.idioma`, the `idioma` parameter of `exportarPlanos`, `exportarPlano` and `guias`, and the preferences of a new account.
- `textos/en.yaml` is the canonical text catalog and the reference for the contract tests; `es.yaml` must have exactly the same keys, placeholders and plural forms (checked both ways). `es.yaml` still holds each key's data types until phase 2.

- Import (`simularImportacion`, `importar`): besides the 8 MB limit, a list or an object with more than 5000 items, more than 300 000 values in all, or nesting deeper than 64 is rejected before decoding it: 400 `error.importar.demasiados` (audit 0.3 N1).

**Version:** the contract is at `0.3.0`.

## 0.2 (2026-12-07)

Add a device (reading side) and the Wall with each home's floor plan. The executor's side (writes) does not change: it is still configured with files.

**New: add a device**
- `GET /conectores/tipos` → `[TipoConector]`: for each reading connector, its fields (`nombre`, `tipo`, `opcional`) and its secrets (`nombre`, `opcional`), taken from `conectores.yaml`; plus `deFabrica`, `saleAInternet`, `reconoce`, `tope` and `noSabe`.
  - Installation fields are not listed: those of type `ruta`, `go2rtc` and `syslog.escucha`, which the installer sets.
  - Each field and each secret carries `etiqueta`, what is shown in Spanish, and its text in `textos.etiqueta`: `conector.campo.<name with _ and lowercase>` and `conector.secreto.<name in lowercase>`. `nombre` is the technical key of the block (`impresora.url`) and is never translated.
- `GET /conectores/bloques` → `[BloqueConector]`: the blocks that are set, with their fields; of each secret only whether it is set (`true`/`false`), never its value.
- `PUT /conectores/{conector}/bloque` `{campos, secretos?}` → `BloqueConector`.
  - Fields are validated against their type; an extra one: 400 `error.conector.de_mas`; a wrong one: 400 `error.conector.campo`.
  - Per secret: if it is absent, it stays as it is (the wizard changes the fields without asking for passwords again); `null` removes it; a string replaces it (stored encrypted).
  - It goes into the audit log without values. The collector reloads only that connector.
- `DELETE /conectores/{conector}/bloque` → 204: the connector is turned off, or goes back to its factory state if it is a factory one.
- `POST /conectores/{conector}/probar` `{campos, secretos?}` → `PruebaConector {ok, duracionMs, leido: [{fuente, conteo, version}], error}`.
  - A single read with the proposed block, without saving it, with a 30 s limit (`error.conector.prueba_tiempo`) and the connector's reading limit. Secrets that are absent are taken from what is saved. It never returns secrets.
  - One test at a time: 429 `error.conector.prueba_ocupada`.
- All of this is admin only and without PIN: it writes to no device. A connector that does not exist or that belongs only to the executor: 404 `error.conector.no_existe`.
- `Conector` (in `GET /ajustes/conectores`) carries `rearme {estado: al_dia | pendiente | fallo, cambiado, armado, error}`.

**New: Wall**
- `POST /casa/pisos/importar` `[Piso]` → `[Piso]`: the home's geometry in the format of `GET /casa/pisos` (the existing one). It replaces the floors; devices on a floor that is no longer present are left without a location; the backgrounds of the floors that remain are kept. Wrong: 400 `error.plano.pisos`.
- `PUT /casa/pisos/{piso}/fondo` (the image, `application/octet-stream`) → `FondoPiso {tipo, bytes, ancho, alto, cambiado}`.
  - The type is recognized by the content: PNG, JPEG or SVG; up to 2 MB.
  - It is stored sanitized: no metadata; an SVG without scripts, event handlers, `foreignObject` or external references.
  - Errors: `error.plano.fondo_grande`, `error.plano.fondo_tipo` and `error.plano.fondo_ilegible`.
- `GET /casa/pisos/{piso}/fondo` → the sanitized image (admin, lector and pared); without a background, 404 `error.plano.sin_fondo`. `DELETE` removes it.
- `GET /casa/pisos/{piso}/fondo` serves an SVG with `Content-Type: image/svg+xml`, `Content-Security-Policy: sandbox; default-src 'none'; style-src 'unsafe-inline'` and `X-Content-Type-Options: nosniff`, on top of the sanitizing: opened directly in the browser, it runs nothing.
- Wall from scratch:
  - `POST /casa/pisos` `PisoNuevo {titulo, orden?, anchoCm, fondoCm}` → 201 `Piso`: an empty floor, without rooms or wall segments. The core sets the id.
  - `PUT /casa/pisos/{piso}` (the same body) changes the name, order or dimensions; its rooms, wall segments and background stay.
  - `DELETE /casa/pisos/{piso}` removes it with its background; its devices are left without a location.
  - Up to 8 floors (`error.plano.demasiados_pisos`); one that does not exist: 404 `error.plano.piso_no_existe`.
- `Piso` carries `anchoCm` and `fondoCm`, the dimensions that stretch the background image; drawn rooms go on top and are optional. Null on an older floor: they come from its wall segments.
- `Piso` carries `fondo` (optional; null, no background).
- Each device's position is the usual one: `PUT /equipos/{equipo}/lugar` with its `piso`, `x` and `y`.

**`conectores.yaml`**
- Version 0.2.0. New rule: the core writes the reading blocks to `ajustes/conectores.json` (and their secrets, encrypted, to its store); the collector reloads only the connector that changed. The executor's stay in its files.

**Adjustments during implementation (0.2)**
- `CampoConector` and each secret of `TipoConector` carry `etiqueta` (in Spanish); `textos.etiqueta`, because `nombre` is the technical key and is never translated.
- `Fuente` carries `nota` (optional). Probes with no devices in the inventory measure the gateway of the default route (`fuente.sondas.puerta`); without one, it is ok with «nothing to measure» (`fuente.sondas.nada`), never «not known».
- The gateway that probes measures (with no devices to monitor) has its metrics, `net.puerta.latencia` and `net.puerta.perdida`, like any other target. If it does not answer, `Resumen` counts it in `problemas` and its state is `caido`; the source stays ok as long as reading works.
- Testing with another destination (fields of type ip, url, direccion or lista different from those of the saved block) does not use the saved secrets: the required ones go in the body, or 400 `error.conector.otro_destino`. So a test cannot send the saved passwords to another device.
- `PisoExportado` carries `anchoCm` and `fondoCm`, optional. The background (the image) does not travel in the file: exporting never fails because of it, and importing a floor that already exists keeps its background and, if the file has no dimensions, its own.

**Version:** the contract at `0.2.0`.

## 0.1 (2026-12-04)

First version of the product. Breaks with what came before without migration: there are no previous installations.

**Removed**
- GitHub: `GET /equipos/github`, the `Github` schema, the `github` connector and its texts.

**Changed**
- The internet provider report: `GET /operacion/proveedor`, `Proveedor` and `ProveedorPeriodo`, with `porProveedor`;
  in the monthly report, outages are `de: proveedor | casa | no_se_sabe`. `Proveedor.nombre` is the one the user set, or null.
- The `pi` connector becomes `host`: any Linux. `GET /operacion/host` answers `SaludHost`, with `esRaspberry`.
  Voltage and throttling (`bajoVoltaje*`, `frenada*`) only come on a Raspberry Pi; if they do not come, they are not known. There is no longer `voltajeConocido` or `frenoConocido`.
  `temperatura` can be null: some machines (and VMs) do not publish it.
- `Conector.descubre` is a list (`[]` = does not discover).
- `onvif` no longer discovers and no longer has `wsd.carpeta`: what WS-Discovery answers comes from the `descubridor` to the `descubrimiento` connector.

**New: first run** (public, no session)
- `GET /primer-arranque` → `{pendiente, huellaCA}`. `huellaCA` is the SHA-256 of the local CA certificate (DER), 64 lowercase hexadecimal characters; the interface groups it for reading.
- `POST /primer-arranque/reclamar` `{codigo}` → `{ficha, vence}`.
  - The code is 8 characters, single use; the installer prints it and `sudo tonatiuh status` repeats it. It expires after 24 h.
  - 5 failures in a row lock for 15 minutes for everyone: 429 with `Retry-After` (seconds) and the text `error.primer_arranque.tope`.
    If someone triggers it, the owner waits or creates the account with `tonatiuh` in the CLI (`nucleo -crear-admin`).
  - Wrong code, 401 `error.primer_arranque.codigo`; expired, 401 `error.primer_arranque.vencido`.
  - The token is opaque, single use, and expires after 30 minutes.
- `POST /primer-arranque/terminar` `{ficha, admin: {usuario, contrasena ≥ 12}, pin (6 to 8 digits), idioma? (es), velocidad? (true), proveedor?, casa?}` → 204.
  - Creates the first admin account, sets the PIN in the executor, saves the language, the provider and the home's name, and turns `velocidad` on or not.
  - Wrong or expired token, 401 `error.primer_arranque.ficha`. Without the executor, 503 and the token stays valid.
- Once finished, all three answer 404 `error.primer_arranque.hecho`, except `GET`, which says `pendiente: false`.

**First-run PIN** (internal, outside `openapi.yaml`)
- The core asks the executor for it over its Unix socket, signed like everything else (`internal/firma`): `POST /pin/fijar` `{pin}` → 204.
- The executor hashes it (`pbkdf2_sha256`, as always), writes it to its PIN file with permissions 0600 and starts using it without restarting.
- Only if there is no PIN: with one already set, 409. The PIN is never stored or logged in the core.

**New: «On your network»**
- `GET /red/observados` → `[Observado]`: `{ip, mac, fabricante, nombreSugerido, vistoUltimo, conectado, enInventario}`. Seen by admin, lector and pared, like pending.
- `POST /equipos/por-aprobar/todos` → `{aprobados}`. Admin only, without PIN. Each one comes in with its `nombreSugerido` (or its MAC), which is edited later.

**New connector: `descubrimiento`**
- Sources `observados` and `camaras`; discovers `[macs, ws-discovery]`; `como: propio`; limit 512 KB and 60 s.
- Fed by the `descubridor` container (ARP, mDNS, SSDP and WS-Discovery) over a Unix socket (`descubridor.socket`).
- What it finds is proposed: MACs to pending and to «On your network», cameras to `GET /camaras/descubiertas`.

**Rules of `conectores.yaml`**
- On out of the box, with no block: `descubrimiento`, `host`, `sondas` and `internet`.
- `velocidad`, depending on the first run, because it reaches the internet. No other one reaches the internet without its block.

**Versions:** the contract and each connector at `0.1.0`.

**Adjustments during implementation (Task 3)**
- `GET /primer-arranque` can return 503 `error.sin_datos.ca` while the edge has not generated the local CA.
- New texts: `error.pin.formato`, `error.pin.puesto` (returned by the executor's `POST /pin/fijar`) and `error.sin_datos.ca`.
- `sondas` and `internet`: their block becomes optional (`'si?'`), since they are factory ones; in the collector's configuration, `false` turns them off.
- Home names removed from texts and descriptions: the TP-Link and the switch are called just that, with no room or model; the descriptions no longer cite 1.x versions. The location key «Wi-Fi del TP-Link» becomes `lugar.wifi_tplink`.
- `descubrimiento` also takes `wsd.carpeta` (the folder shared with the descubridor for WS-Discovery). New text `lugar.red` («on the network»).
- `plantillas.yaml`: `prohibidos` comes empty; each home's ports go in `protegidos.json`.
- `agentes.yaml`: no references to the home; TLS with the broker's own CA, generated by the core.
- `GET /red/observados` is no longer seen by the wall, only by admin and lector: it carries the IPs and MACs of the whole network.
- `host`: a Raspberry Pi is recognized by the hwmon `rpi_volt` or by `get_throttled` (`/proc/device-tree` is not visible in the container). With a newer kernel only the current undervoltage is known; throttling and the voltage history stay absent and in `noSabe`.
- First run: `pendiente` is true while the admin account or the PIN is missing. If there is an admin and the executor has no PIN, the core reopens the wizard with a new code (in `primer-arranque.txt`); when finished only the PIN is set and no other account is created. Without a PIN, the executor rejects every write.
