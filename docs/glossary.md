# Glossary: Spanish → English (0.4, phase A)

The single source for the 0.4 rename (design: `diseno/2026-12-09-0.4-design.md`, §A). Backend, Frontend and Release rename **only** with
this table. Approved by the arquitecto on 2026-12-09 (decisions and the persisted plan), after a correction pass on compound word order.

How to read it:
- One table per area, Spanish → English. A row whose English is the same as the Spanish stays as it is (protocols, brands, `Tonatiuh`,
  words that are already English).
- Style is kept: camelCase stays camelCase, snake_case stays snake_case, kebab stays kebab, env vars stay UPPER_SNAKE, Go packages are one
  lowercase word.
- Proper nouns, brands and protocols are not translated: Tonatiuh, Cisco, TP-Link (`tplink`), Tapo, Dahua, ONVIF, RTSP, Bambu, IPP, UPnP,
  SNMP, MQTT, TFTP, mDNS, SSDP, WS-Discovery (`wsd`), go2rtc, mosquitto, EWC.
- The UI texts don't change (English is canonical since 0.3 and Spanish is the translation); only the **keys** of the texts are renamed.
- Everything that already lives on users' machines or on other computers is listed again in «Persisted: needs migration or compatibility»
  at the end (design §A.4–A.6).
- Compound keys read as English: modifier before noun (`printer_url`, `bad_signal`), state after the thing in snake keys and enum
  values (`radio_off`, `channel_full`), negations as English negations (`never_seen`, `not_found`, `unchecked`).

## Decisions (approved; terms where English is ambiguous)

| Spanish | Recommended | Alternatives | Why |
|---|---|---|---|
| equipo / aparato | **device** | host, node | «equipo» never means *team* here; `host` is the machine running Tonatiuh (connector `host`). |
| núcleo | **core** | server, hub | The service with the API and the databases. |
| recolector | **collector** | reader, poller | Reads devices; never writes. |
| ejecutor | **executor** | writer, actuator | The only one that writes to devices (with PIN). |
| descubridor / descubrimiento | **discovery** | scanner | Service and connector `discovery`. |
| puerta (the HTTPS front container) | **edge** | gateway, proxy | `gateway` would collide with the network's *default gateway* (`puerta de enlace`, sondas 0.2), `proxy` undersells it (TLS, CA, static files). |
| puertas (nucleo.json) | **trustedProxies** | | The addresses whose `X-Forwarded-For` is trusted. |
| pared | **wall** | kiosk, display | The wall-mounted screen and its keys (`wall`, `wallKey`). |
| lector (role) | **viewer** | reader | Read-only account; `reader` reads like a device reader. |
| bitácora | **auditLog** (package `auditlog`) | log, journal | Hash-chained audit trail; `log` collides with logging (`registro` → `logging`). |
| asiento | **auditEntry** | entry, record | |
| diario (executor) | **journal** | | The executor's append-only file of actions in flight. |
| respaldo (device configuration copy) | **backup** (API, package `backups`) | configBackup | The API only ever means a switch's configuration backup. |
| copia (encrypted copy of Tonatiuh's data) | **archive** (`archives`, CLI `archive`) | encryptedBackup | Keeps it apart from device backups and from the CLI `backup` (the local full backup). |
| ficha (first-run claim) | **token** | ticket | The short-lived token you get for the first-run code. |
| ficha (device datasheet, Wi-Fi client) | **detail** (`wifiClientDetail`) / **profile** | card | Two meanings in Spanish: kept apart in English. |
| fondo | **background** (floor image) / **depth** (`depthCm`, a room's depth) | | Two meanings in Spanish: `Piso.fondo` is the image, `Cuarto.fondo`/`fondoCm` the depth. |
| lugar | **location** | place, position | Where a device sits on the floor plan. |
| plano / piso / cuarto / muro / maqueta / terreno | **floorPlan / floor / room / wallSegment / layout / lot** | | `muro` (a segment drawn on the floor plan) is **wallSegment**, so `wall` stays the screen (`pared`). |
| rearme | **reload** | rearm | Hot reload of one connector. |
| sondas | **probes** | | Connector and source `probes`. |
| velocidad (connector, source) | **speedtest** | speed | The connector measures with a speed test; the field stays `speed`. |
| programada | **scheduledChange** | scheduled, job | A port change scheduled for later; `scheduled` alone is an adjective. |
| simulacro | **dryRun** | simulation | |
| hallazgo | **finding** | issue | Audit and Health findings. |
| silencio / silenciar / oír | **silence / silence / unsilence** | mute | |
| aviso | **warning** (state) / **notice** (`avisos` folder) | alert | `alerta` stays `alert` (pieces). |
| alta / baja (agent, account) | **enroll / revoke** | create/delete | Severity `alta/media/baja` is **high/medium/low**. |
| prender / apagar | **on / off** (actions), **enable** (plan step) | power on/off | `poe_prender` → `poe_on`. |
| darPorBueno | **acceptPlan** (`/accept`) | markGood | |
| porAprobar | **pending** (`listPending`) | toApprove | |
| expediente | **record** (`macRecord`) | dossier, history | Everything known about a MAC. |
| linea (de tiempo) | **timeline** (package `timeline`) | | `renglon` (a configuration line) is **line**. |
| portada | **cover** (Bambu) | home | The print's cover image. |
| primer arranque | **firstRun** (package `firstrun`) | firstStart, setup | |
| fallo (package) | **fault** | errors, apierr | Error with HTTP status and text key; `failed` is the enum value. |
| firma (package, release/firma) | **signing** | signature | HMAC between services / release signatures. |
| previo (package) | **legacy** | previous | Imports from the previous app. |
| arranque (package) | **bootstrap** | startup | |
| base (package) | **db** | | SQLite opening, migrations, transactions. |
| syslogred (package) | **syslogd** | syslognet | The UDP syslog receiver. |
| registro (CLI `registro`, package) | **logs** (CLI) / **logging** (package) | | |
| estado (CLI) | **status** | state | Everywhere else `estado` is **state**. |
| tope | **limit** | cap | `topado` → **capped**. |
| zona | **timezone** | zone | |
| almacen | **store** | vault | The collector's private folder (secrets, marks). |
| ajustes | **settings** | | |
| operacion (DB, API tag) | **operations** | | `operacion.db` → `operations.db`. |
| sombra (collector) | **shadow** | | Shadow mode (half rate next to the old app). |
| lista (enum) | **ready** (printer state) / **list** (field type) | | Two meanings, kept apart by area. |

## Core vocabulary

| Spanish | English | Spanish | English | Spanish | English |
|---|---|---|---|---|---|
| inventario | inventory | fuente | source | lectura | reading |
| conector | connector | bloque | block | secreto | secret |
| salud | health | incidente | incident | métrica | metric |
| vecino | neighbor | cliente | client | enlace | link |
| puerto | port | troncal | trunk | plantilla | template |
| acción | action | plan | plan | permiso | permission |
| bloqueo (Wi-Fi) | block | intocable | untouchable | protegido | protected |
| pendiente | pending | retirado | retired | etapa | stage |
| vigilancia | monitoring | presencia | presence | observado | observed |
| agente | agent | computadora | computer | impresora | printer |
| cámara / flujo | camera / stream | panel / pieza / escena | panel / piece / scene | sesión | session |
| usuario / cuenta | user / account | llave | key | huella | fingerprint |
| proveedor | provider | consumo | usage | caída | outage |
| bajada / subida | download / upload | entrada / salida (tráfico) | in / out | pérdida / latencia | loss / latency |
| importar / exportar | import / export | revisión | revision | deshacer | undo |
| resumen | summary | reporte / informe | report | tendencia | trend |


## Contract

### contract files (160)

| Spanish | English |
|---|---|
| `contrato/README.md` | `contract/README.md` |
| `contrato/acciones.yaml` | `contract/actions.yaml` |
| `contrato/agentes.yaml` | `contract/agents.yaml` |
| `contrato/bloqueos.yaml` | `contract/blocks.yaml` |
| `contrato/camaras.yaml` | `contract/cameras.yaml` |
| `contrato/conectores.yaml` | `contract/connectors.yaml` |
| `contrato/ejemplos/accionEstado.json` | `contract/examples/actionState.json` |
| `contrato/ejemplos/accionesDisponibles.json` | `contract/examples/availableActions.json` |
| `contrato/ejemplos/acerca.json` | `contract/examples/about.json` |
| `contrato/ejemplos/agente.json` | `contract/examples/agent.json` |
| `contrato/ejemplos/aplicarPlan.json` | `contract/examples/applyPlan.json` |
| `contrato/ejemplos/aprobarTodos.json` | `contract/examples/approveAll.json` |
| `contrato/ejemplos/aps.json` | `contract/examples/aps.json` |
| `contrato/ejemplos/auditoria.json` | `contract/examples/audit.json` |
| `contrato/ejemplos/bambu.json` | `contract/examples/bambu.json` |
| `contrato/ejemplos/bitacora.json` | `contract/examples/auditLog.json` |
| `contrato/ejemplos/bloqueosWifi.json` | `contract/examples/wifiBlocks.json` |
| `contrato/ejemplos/bloquesConector.json` | `contract/examples/connectorBlocks.json` |
| `contrato/ejemplos/buscar.json` | `contract/examples/search.json` |
| `contrato/ejemplos/camarasDescubiertas.json` | `contract/examples/discoveredCameras.json` |
| `contrato/ejemplos/cambiarBloqueoWifi.json` | `contract/examples/changeWifiBlock.json` |
| `contrato/ejemplos/cambioBloqueoWifi.json` | `contract/examples/wifiBlockChange.json` |
| `contrato/ejemplos/casaPisos.json` | `contract/examples/homeFloors.json` |
| `contrato/ejemplos/casaResumen.json` | `contract/examples/homeSummary.json` |
| `contrato/ejemplos/catalogos.json` | `contract/examples/catalogs.json` |
| `contrato/ejemplos/clavesMetricas.json` | `contract/examples/metricKeys.json` |
| `contrato/ejemplos/clientesWifi.json` | `contract/examples/wifiClients.json` |
| `contrato/ejemplos/compararPuertos.json` | `contract/examples/comparePorts.json` |
| `contrato/ejemplos/compararRespaldos.json` | `contract/examples/compareBackups.json` |
| `contrato/ejemplos/comprobarPlan.json` | `contract/examples/checkPlan.json` |
| `contrato/ejemplos/computadoras.json` | `contract/examples/computers.json` |
| `contrato/ejemplos/conectores.json` | `contract/examples/connectors.json` |
| `contrato/ejemplos/configCambios.json` | `contract/examples/configChanges.json` |
| `contrato/ejemplos/confirmarProgramada.json` | `contract/examples/confirmScheduledChange.json` |
| `contrato/ejemplos/corridasProgramada.json` | `contract/examples/scheduledChangeRuns.json` |
| `contrato/ejemplos/crearAgente.json` | `contract/examples/createAgent.json` |
| `contrato/ejemplos/crearEnlace.json` | `contract/examples/createLink.json` |
| `contrato/ejemplos/crearEquipo.json` | `contract/examples/createDevice.json` |
| `contrato/ejemplos/crearLlavePared.json` | `contract/examples/createWallKey.json` |
| `contrato/ejemplos/crearPanel.json` | `contract/examples/createPanel.json` |
| `contrato/ejemplos/crearPiso.json` | `contract/examples/createFloor.json` |
| `contrato/ejemplos/crearUsuario.json` | `contract/examples/createUser.json` |
| `contrato/ejemplos/darPorBueno.json` | `contract/examples/acceptPlan.json` |
| `contrato/ejemplos/descubrirCamaras.json` | `contract/examples/discoverCameras.json` |
| `contrato/ejemplos/deshacer.json` | `contract/examples/undo.json` |
| `contrato/ejemplos/deshacerPlan.json` | `contract/examples/undoPlan.json` |
| `contrato/ejemplos/diagrama.json` | `contract/examples/diagram.json` |
| `contrato/ejemplos/direcciones.json` | `contract/examples/addresses.json` |
| `contrato/ejemplos/editarEnlace.json` | `contract/examples/editLink.json` |
| `contrato/ejemplos/editarEquipo.json` | `contract/examples/editDevice.json` |
| `contrato/ejemplos/editarPiso.json` | `contract/examples/editFloor.json` |
| `contrato/ejemplos/editarUsuario.json` | `contract/examples/editUser.json` |
| `contrato/ejemplos/ejecutarAccion.json` | `contract/examples/runAction.json` |
| `contrato/ejemplos/energia.json` | `contract/examples/power.json` |
| `contrato/ejemplos/entrar.json` | `contract/examples/login.json` |
| `contrato/ejemplos/entrarPared.json` | `contract/examples/wallLogin.json` |
| `contrato/ejemplos/equipo.json` | `contract/examples/device.json` |
| `contrato/ejemplos/estadisticas.json` | `contract/examples/statistics.json` |
| `contrato/ejemplos/etiquetas.json` | `contract/examples/labels.json` |
| `contrato/ejemplos/evento.accion.json` | `contract/examples/event.action.json` |
| `contrato/ejemplos/evento.bambu.json` | `contract/examples/event.bambu.json` |
| `contrato/ejemplos/evento.bloqueoWifi.json` | `contract/examples/event.wifiBlock.json` |
| `contrato/ejemplos/evento.estado.json` | `contract/examples/event.state.json` |
| `contrato/ejemplos/evento.fuente.json` | `contract/examples/event.source.json` |
| `contrato/ejemplos/evento.internet.json` | `contract/examples/event.internet.json` |
| `contrato/ejemplos/evento.inventario.json` | `contract/examples/event.inventory.json` |
| `contrato/ejemplos/evento.latido.json` | `contract/examples/event.heartbeat.json` |
| `contrato/ejemplos/evento.plan.json` | `contract/examples/event.plan.json` |
| `contrato/ejemplos/evento.programada.json` | `contract/examples/event.scheduledChange.json` |
| `contrato/ejemplos/evento.puerto.json` | `contract/examples/event.port.json` |
| `contrato/ejemplos/evento.resumen.json` | `contract/examples/event.summary.json` |
| `contrato/ejemplos/evento.tarea.json` | `contract/examples/event.task.json` |
| `contrato/ejemplos/evento.trafico.json` | `contract/examples/event.traffic.json` |
| `contrato/ejemplos/evento.wifi.json` | `contract/examples/event.wifi.json` |
| `contrato/ejemplos/eventosRed.json` | `contract/examples/networkEvents.json` |
| `contrato/ejemplos/expediente.json` | `contract/examples/record.json` |
| `contrato/ejemplos/expedienteMac.json` | `contract/examples/macRecord.json` |
| `contrato/ejemplos/exportar.json` | `contract/examples/export.json` |
| `contrato/ejemplos/fichaWifi.json` | `contract/examples/wifiClientDetail.json` |
| `contrato/ejemplos/flujoCamara.json` | `contract/examples/cameraStream.json` |
| `contrato/ejemplos/foto.json` | `contract/examples/snapshot.json` |
| `contrato/ejemplos/fuentes.json` | `contract/examples/sources.json` |
| `contrato/ejemplos/guardarDiagrama.json` | `contract/examples/saveDiagram.json` |
| `contrato/ejemplos/guardarPanel.json` | `contract/examples/savePanel.json` |
| `contrato/ejemplos/guias.json` | `contract/examples/guides.json` |
| `contrato/ejemplos/importar.json` | `contract/examples/import.json` |
| `contrato/ejemplos/importarPisos.json` | `contract/examples/importFloors.json` |
| `contrato/ejemplos/impresora.json` | `contract/examples/printer.json` |
| `contrato/ejemplos/incidentes.json` | `contract/examples/incidents.json` |
| `contrato/ejemplos/internet.json` | `contract/examples/internet.json` |
| `contrato/ejemplos/lineaTiempo.json` | `contract/examples/timeline.json` |
| `contrato/ejemplos/listarCamaras.json` | `contract/examples/listCameras.json` |
| `contrato/ejemplos/listarEquipos.json` | `contract/examples/listDevices.json` |
| `contrato/ejemplos/listarLlavesPared.json` | `contract/examples/listWallKeys.json` |
| `contrato/ejemplos/listarRespaldos.json` | `contract/examples/listBackups.json` |
| `contrato/ejemplos/listarSesiones.json` | `contract/examples/listSessions.json` |
| `contrato/ejemplos/listarUsuarios.json` | `contract/examples/listUsers.json` |
| `contrato/ejemplos/mapaDistancia.json` | `contract/examples/distanceMap.json` |
| `contrato/ejemplos/maqueta.json` | `contract/examples/layout.json` |
| `contrato/ejemplos/metrica.json` | `contract/examples/metric.json` |
| `contrato/ejemplos/moverEquipo.json` | `contract/examples/moveDevice.json` |
| `contrato/ejemplos/observados.json` | `contract/examples/observed.json` |
| `contrato/ejemplos/ordenarPaneles.json` | `contract/examples/sortPanels.json` |
| `contrato/ejemplos/panelPared.json` | `contract/examples/wallPanel.json` |
| `contrato/ejemplos/paneles.json` | `contract/examples/panels.json` |
| `contrato/ejemplos/planEstado.json` | `contract/examples/planState.json` |
| `contrato/ejemplos/planReemplazo.json` | `contract/examples/replacementPlan.json` |
| `contrato/ejemplos/plantillasPuerto.json` | `contract/examples/portTemplates.json` |
| `contrato/ejemplos/ponerBloqueConector.json` | `contract/examples/setConnectorBlock.json` |
| `contrato/ejemplos/ponerFondoPiso.json` | `contract/examples/setFloorBackground.json` |
| `contrato/ejemplos/porAprobar.json` | `contract/examples/listPending.json` |
| `contrato/ejemplos/preferenciasPropias.json` | `contract/examples/ownPreferences.json` |
| `contrato/ejemplos/prenderPlan.json` | `contract/examples/enablePlanPort.json` |
| `contrato/ejemplos/presencia.json` | `contract/examples/presence.json` |
| `contrato/ejemplos/presenciaLinea.json` | `contract/examples/presenceTimeline.json` |
| `contrato/ejemplos/primerArranque.json` | `contract/examples/firstRun.json` |
| `contrato/ejemplos/probarCamara.json` | `contract/examples/testCamera.json` |
| `contrato/ejemplos/probarConector.json` | `contract/examples/testConnector.json` |
| `contrato/ejemplos/programadas.json` | `contract/examples/scheduledChanges.json` |
| `contrato/ejemplos/programar.json` | `contract/examples/scheduleChange.json` |
| `contrato/ejemplos/proveedor.json` | `contract/examples/provider.json` |
| `contrato/ejemplos/puedeBloquear.json` | `contract/examples/canBlock.json` |
| `contrato/ejemplos/puerto.json` | `contract/examples/port.json` |
| `contrato/ejemplos/quienSoy.json` | `contract/examples/whoAmI.json` |
| `contrato/ejemplos/quitarLugar.json` | `contract/examples/removeLocation.json` |
| `contrato/ejemplos/reactivarEquipo.json` | `contract/examples/reactivateDevice.json` |
| `contrato/ejemplos/reclamarPrimerArranque.json` | `contract/examples/claimFirstRun.json` |
| `contrato/ejemplos/reemplazar.json` | `contract/examples/replace.json` |
| `contrato/ejemplos/regresarPlan.json` | `contract/examples/revertPlan.json` |
| `contrato/ejemplos/reporte.json` | `contract/examples/report.json` |
| `contrato/ejemplos/reportes.json` | `contract/examples/reports.json` |
| `contrato/ejemplos/retirarEquipo.json` | `contract/examples/retireDevice.json` |
| `contrato/ejemplos/revisiones.json` | `contract/examples/revisions.json` |
| `contrato/ejemplos/revocarAgente.json` | `contract/examples/revokeAgent.json` |
| `contrato/ejemplos/rotarAgente.json` | `contract/examples/rotateAgent.json` |
| `contrato/ejemplos/routerTplink.json` | `contract/examples/routerTplink.json` |
| `contrato/ejemplos/salud.json` | `contract/examples/health.json` |
| `contrato/ejemplos/saludHost.json` | `contract/examples/hostHealth.json` |
| `contrato/ejemplos/simulacro.json` | `contract/examples/dryRun.json` |
| `contrato/ejemplos/simularImportacion.json` | `contract/examples/simulateImport.json` |
| `contrato/ejemplos/simularProgramada.json` | `contract/examples/simulateScheduledChange.json` |
| `contrato/ejemplos/sinIdentificar.json` | `contract/examples/unidentified.json` |
| `contrato/ejemplos/subirRespaldo.json` | `contract/examples/uploadBackup.json` |
| `contrato/ejemplos/switch.json` | `contract/examples/switch.json` |
| `contrato/ejemplos/switches.json` | `contract/examples/switches.json` |
| `contrato/ejemplos/syslog.json` | `contract/examples/syslog.json` |
| `contrato/ejemplos/tendencias.json` | `contract/examples/trends.json` |
| `contrato/ejemplos/tiposConector.json` | `contract/examples/connectorTypes.json` |
| `contrato/ejemplos/tomarRespaldo.json` | `contract/examples/takeBackup.json` |
| `contrato/ejemplos/vecinos.json` | `contract/examples/neighbors.json` |
| `contrato/ejemplos/verRespaldo.json` | `contract/examples/viewBackup.json` |
| `contrato/ejemplos/verificarBitacora.json` | `contract/examples/verifyAuditLog.json` |
| `contrato/ejemplos/versiones.json` | `contract/examples/versions.json` |
| `contrato/ejemplos/viva.json` | `contract/examples/live.json` |
| `contrato/eventos.yaml` | `contract/events.yaml` |
| `contrato/openapi.yaml` | `contract/openapi.yaml` |
| `contrato/plantillas.yaml` | `contract/templates.yaml` |
| `contrato/textos/en.yaml` | `contract/texts/en.yaml` |
| `contrato/textos/es.yaml` | `contract/texts/es.yaml` |
| `contrato/textos/valores.yaml` | `contract/texts/values.yaml` |

### contrato/acciones.yaml keys (16)

| Spanish | English |
|---|---|
| `version` | `version` |
| `reglas` | `rules` |
| `acciones` | `actions` |
| `apagar` | `off` |
| `objetivo` | `target` |
| `verifica` | `verifies` |
| `deshace` | `undoes` |
| `prender` | `on` |
| `bounce` | `bounce` |
| `descripcion` | `description` |
| `vlan` | `vlan` |
| `poe_apagar` | `poe_off` |
| `poe_prender` | `poe_on` |
| `poe_reiniciar` | `poe_restart` |
| `probar_cable` | `cable_test` |
| `guardar` | `save` |

### contrato/agentes.yaml keys (40)

Agent protocol v1 (Spanish) stays accepted until 1.0 (design §A.5); v2 uses these names.

| Spanish | English |
|---|---|
| `version` | `version` |
| `reglas` | `rules` |
| `conexion` | `connection` |
| `protocolo` | `protocol` |
| `puerto` | `port` |
| `tls` | `tls` |
| `qos` | `qos` |
| `retener` | `retain` |
| `tema` | `topic` |
| `usuario` | `user` |
| `topes` | `limits` |
| `mensajeKb` | `messageKb` |
| `minimoS` | `minIntervalS` |
| `sugeridoS` | `suggestedS` |
| `calladoS` | `silentS` |
| `agentes` | `agents` |
| `discos` | `disks` |
| `servicios` | `services` |
| `publica` | `publishes` |
| `v` | `v` |
| `enviado` | `sent` |
| `cpu` | `cpu` |
| `ram` | `ram` |
| `encendido_h` | `uptime_h` |
| `nombre` | `name` |
| `pct` | `pct` |
| `libre_gb` | `free_gb` |
| `activo` | `active` |
| `so` | `os` |
| `parches` | `patches` |
| `pendientes` | `pending` |
| `revisado` | `reviewed` |
| `heredado` | `legacy` |
| `disco_c` | `disk_c` |
| `disco_e` | `disk_e` |
| `sshd` | `sshd` |
| `nunca` | `never` |
| `ejemplo` | `example` |
| `mensaje` | `message` |
| `porComprobar` | `unverified` |

### contrato/bloqueos.yaml keys (17)

| Spanish | English |
|---|---|
| `version` | `version` |
| `reglas` | `rules` |
| `porHora` | `perHour` |
| `variables` | `variables` |
| `mac` | `mac` |
| `marca` | `brand` |
| `ordenes` | `orders` |
| `leer` | `read` |
| `modo` | `mode` |
| `orden` | `order` |
| `bloquear` | `block` |
| `deshace` | `undoes` |
| `desbloquear` | `unblock` |
| `sacar` | `eject` |
| `sesion` | `session` |
| `cuenta` | `account` |
| `porComprobar` | `unverified` |

### contrato/camaras.yaml keys (16)

| Spanish | English |
|---|---|
| `version` | `version` |
| `reglas` | `rules` |
| `Probar antes de dar de alta` | `Test before adding` |
| `onvif` | `onvif` |
| `device` | `device` |
| `media` | `media` |
| `nunca` | `never` |
| `servicios` | `services` |
| `operaciones` | `operations` |
| `rtsp` | `rtsp` |
| `descubrir` | `discover` |
| `a` | `a` |
| `tipo` | `type` |
| `esperaS` | `waitS` |
| `cadaS` | `intervalS` |
| `porComprobar` | `unverified` |

### contrato/conectores.yaml keys (79)

| Spanish | English |
|---|---|
| `version` | `version` |
| `reglas` | `rules` |
| `Encendidos de fábrica, sin bloque` | `On out of the box, with no block` |
| `configuracion y secretos van por servicio` | `configuration and secrets go per service` |
| `Un campo o un secreto con «?» es opcional` | `A field or secret marked «?» is optional` |
| `Un pánico se reintenta con espera creciente (el doble cada vez, hasta 30 min; vuelve a su ritmo al leer bien) y el error dice cuándo. Una lectura colgada no se puede matar` | `A panic is retried with a growing wait (doubling each time, up to 30 min; back to its pace after a good read) and the error says when. A hung read cannot be killed` |
| `Memoria` | `Memory` |
| `Descubrir (descubre) solo propone` | `Discovery only proposes` |
| `escribe` | `writes` |
| `acciones` | `actions` |
| `plantillas` | `templates` |
| `respaldo` | `backup` |
| `bloqueos` | `blocks` |
| `luz` | `light` |
| `conectores` | `connectors` |
| `cisco-ios` | `cisco-ios` |
| `fuentes` | `sources` |
| `descubre` | `discovers` |
| `reconoce` | `recognizes` |
| `marca` | `brand` |
| `modelo` | `model` |
| `como` | `how` |
| `configuracion` | `configuration` |
| `recolector` | `collector` |
| `switch.host` | `switch.host` |
| `switch.puerto` | `switch.port` |
| `switches` | `switches` |
| `ejecutor` | `executor` |
| `switch` | `switch` |
| `puerto` | `port` |
| `tftp` | `tftp` |
| `protegidos` | `protected` |
| `secretos` | `secrets` |
| `tope` | `limit` |
| `lecturaKb` | `readingKb` |
| `minimoS` | `minIntervalS` |
| `noSabe` | `unknowns` |
| `cisco-ewc` | `cisco-ewc` |
| `ewc.url` | `ewc.url` |
| `ewc.huella` | `ewc.fingerprint` |
| `ewc.direccion` | `ewc.address` |
| `tapo` | `tapo` |
| `go2rtc` | `go2rtc` |
| `fuentesCamaras` | `cameraSources` |
| `dahua` | `dahua` |
| `onvif` | `onvif` |
| `rtsp` | `rtsp` |
| `bambu` | `bambu` |
| `bambu.servidor` | `bambu.server` |
| `ipp` | `ipp` |
| `impresora.url` | `printer.url` |
| `impresora.ip` | `printer.ip` |
| `pc` | `pc` |
| `computadora.broker` | `computer.broker` |
| `computadora.tema` | `computer.topic` |
| `computadora.mac` | `computer.mac` |
| `computadora.campos` | `computer.fields` |
| `agente` | `agent` |
| `upnp` | `upnp` |
| `modem` | `modem` |
| `upnp.descripcion` | `upnp.description` |
| `tplink` | `tplink` |
| `tplink.url` | `tplink.url` |
| `tplink.puerto` | `tplink.port` |
| `sondas` | `probes` |
| `internet` | `internet` |
| `velocidad` | `speed` |
| `velocidad.url` | `speed.url` |
| `host` | `host` |
| `host.raiz` | `host.root` |
| `host.disco` | `host.disk` |
| `descubrimiento` | `discovery` |
| `mDNS` | `mDNS` |
| `SSDP o WS-Discovery` | `SSDP or WS-Discovery` |
| `descubridor.socket` | `discovery.socket` |
| `wsd.carpeta` | `wsd.folder` |
| `syslog` | `syslog` |
| `syslog.escucha` | `syslog.listen` |
| `syslog.carpeta` | `syslog.folder` |

### contrato/plantillas.yaml keys (29)

| Spanish | English |
|---|---|
| `version` | `version` |
| `reglas` | `rules` |
| `Prender es aparte y al final` | `Enabling is separate and last` |
| `prohibidos` | `forbidden` |
| `variables` | `variables` |
| `descripcion` | `description` |
| `tipo` | `type` |
| `maximo` | `max` |
| `patron` | `pattern` |
| `vlan` | `vlan` |
| `minimo` | `min` |
| `existe` | `exists` |
| `defecto` | `default` |
| `esperas` | `waits` |
| `enlace` | `link` |
| `vecino` | `neighbor` |
| `conPoe` | `withPoe` |
| `plantillas` | `templates` |
| `ap` | `ap` |
| `renglones` | `lines` |
| `id` | `id` |
| `renglon` | `line` |
| `familia` | `family` |
| `via` | `via` |
| `quitar` | `remove` |
| `corta` | `cuts` |
| `porComprobar` | `unverified` |
| `pc` | `pc` |
| `callado` | `silent` |

### connector ids (18)

| Spanish | English |
|---|---|
| `cisco-ios` | `cisco-ios` |
| `cisco-ewc` | `cisco-ewc` |
| `tapo` | `tapo` |
| `dahua` | `dahua` |
| `onvif` | `onvif` |
| `rtsp` | `rtsp` |
| `bambu` | `bambu` |
| `ipp` | `ipp` |
| `pc` | `pc` |
| `agente` | `agent` |
| `upnp` | `upnp` |
| `tplink` | `tplink` |
| `sondas` | `probes` |
| `internet` | `internet` |
| `velocidad` | `speedtest` |
| `host` | `host` |
| `descubrimiento` | `discovery` |
| `syslog` | `syslog` |

### source ids (fuentes) (16)

| Spanish | English |
|---|---|
| `switch` | `switch` |
| `ewc` | `ewc` |
| `vecinos` | `neighbors` |
| `camaras` | `cameras` |
| `bambu` | `bambu` |
| `impresora` | `printer` |
| `computadora` | `computer` |
| `agentes` | `agents` |
| `consumo` | `usage` |
| `tplink` | `tplink` |
| `sondas` | `probes` |
| `internet` | `internet` |
| `velocidad` | `speedtest` |
| `host` | `host` |
| `observados` | `observed` |
| `syslog` | `syslog` |

### connector discovery kinds (2)

| Spanish | English |
|---|---|
| `macs` | `macs` |
| `ws-discovery` | `ws-discovery` |

### connector write kinds (5)

| Spanish | English |
|---|---|
| `acciones` | `actions` |
| `plantillas` | `templates` |
| `respaldo` | `backup` |
| `bloqueos` | `blocks` |
| `luz` | `light` |

### connector services (2)

| Spanish | English |
|---|---|
| `recolector` | `collector` |
| `ejecutor` | `executor` |

### connector config fields (recolector) (27)

| Spanish | English |
|---|---|
| `switch.host` | `switch.host` |
| `switch.puerto` | `switch.port` |
| `switches` | `switches` |
| `ewc.url` | `ewc.url` |
| `ewc.huella` | `ewc.fingerprint` |
| `go2rtc` | `go2rtc` |
| `fuentesCamaras` | `cameraSources` |
| `bambu.servidor` | `bambu.server` |
| `impresora.url` | `printer.url` |
| `impresora.ip` | `printer.ip` |
| `computadora.broker` | `computer.broker` |
| `computadora.tema` | `computer.topic` |
| `computadora.mac` | `computer.mac` |
| `computadora.campos` | `computer.fields` |
| `modem` | `modem` |
| `upnp.descripcion` | `upnp.description` |
| `tplink.url` | `tplink.url` |
| `tplink.puerto` | `tplink.port` |
| `sondas` | `probes` |
| `internet` | `internet` |
| `velocidad.url` | `speed.url` |
| `host.raiz` | `host.root` |
| `host.disco` | `host.disk` |
| `descubridor.socket` | `discovery.socket` |
| `wsd.carpeta` | `wsd.folder` |
| `syslog.escucha` | `syslog.listen` |
| `syslog.carpeta` | `syslog.folder` |

### connector config fields (ejecutor) (7)

| Spanish | English |
|---|---|
| `switch` | `switch` |
| `puerto` | `port` |
| `tftp` | `tftp` |
| `protegidos` | `protected` |
| `switches` | `switches` |
| `ewc.direccion` | `ewc.address` |
| `bambu.servidor` | `bambu.server` |

### connector secrets (recolector) (12)

| Spanish | English |
|---|---|
| `SW_USUARIO` | `SW_USER` |
| `SW_AUTH` | `SW_AUTH` |
| `SW_PRIV` | `SW_PRIV` |
| `EWC_USUARIO` | `EWC_USER` |
| `EWC_CONTRASENA` | `EWC_PASSWORD` |
| `BAMBU_UID` | `BAMBU_UID` |
| `BAMBU_SERIE` | `BAMBU_SERIAL` |
| `BAMBU_TOKEN` | `BAMBU_TOKEN` |
| `MQTT_USUARIO` | `MQTT_USER` |
| `MQTT_CONTRASENA` | `MQTT_PASSWORD` |
| `TPLINK_USUARIO` | `TPLINK_USER` |
| `TPLINK_CONTRASENA` | `TPLINK_PASSWORD` |

### connector secrets (ejecutor) (10)

| Spanish | English |
|---|---|
| `SW_RW_USUARIO` | `SW_RW_USER` |
| `SW_RW_AUTH` | `SW_RW_AUTH` |
| `SW_RW_PRIV` | `SW_RW_PRIV` |
| `ewc_ed25519` | `ewc_ed25519` |
| `ewc_usuario` | `ewc_user` |
| `ewc_host` | `ewc_host` |
| `ewc_intocables.json` | `ewc_untouchables.json` |
| `BAMBU_UID` | `BAMBU_UID` |
| `BAMBU_SERIE` | `BAMBU_SERIAL` |
| `BAMBU_TOKEN` | `BAMBU_TOKEN` |

### switch action ids (10)

| Spanish | English |
|---|---|
| `apagar` | `off` |
| `prender` | `on` |
| `bounce` | `bounce` |
| `descripcion` | `description` |
| `vlan` | `vlan` |
| `poe_apagar` | `poe_off` |
| `poe_prender` | `poe_on` |
| `poe_reiniciar` | `poe_restart` |
| `probar_cable` | `cable_test` |
| `guardar` | `save` |

### port template ids (2)

| Spanish | English |
|---|---|
| `ap` | `ap` |
| `pc` | `pc` |

### value vocabularies (1)

| Spanish | English |
|---|---|
| `asiento.que` | `auditEntry.what` |

### value vocabulary entries (83)

Entries with a space or a colon (`accion: apagar`, `borrar usuario`…) are **stored audit-log values** (`asientos.que`): persisted, read as-is, mapped by the API to the English shown here. The camelCase ones are operationIds stored the same way and map to the operation's English name.

| Spanish | English |
|---|---|
| `accion: apagar` | `action: off` |
| `accion: prender` | `action: on` |
| `accion: bounce` | `action: bounce` |
| `accion: descripcion` | `action: description` |
| `accion: vlan` | `action: vlan` |
| `accion: poe_apagar` | `action: poe_off` |
| `accion: poe_prender` | `action: poe_on` |
| `accion: poe_reiniciar` | `action: poe_restart` |
| `accion: probar_cable` | `action: cable_test` |
| `accion: guardar` | `action: save` |
| `bloqueo` | `block` |
| `luz de la impresora 3D` | `3D printer light` |
| `entrar` | `login` |
| `entrar pared` | `wall login` |
| `salir` | `logout` |
| `cerrar sesión` | `close session` |
| `crear usuario` | `create user` |
| `editar usuario` | `edit user` |
| `borrar usuario` | `delete user` |
| `crear llave de pared` | `create wall key` |
| `revocar llave de pared` | `revoke wall key` |
| `respaldo: tomar` | `backup: take` |
| `respaldo: subir` | `backup: upload` |
| `respaldo: importar` | `backup: import` |
| `respaldo: descargar` | `backup: download` |
| `respaldo: borrar` | `backup: delete` |
| `respaldo: podar` | `backup: prune` |
| `inventario: alta` | `inventory: enroll` |
| `inventario: edición` | `inventory: edit` |
| `inventario: lugar` | `inventory: location` |
| `inventario: retiro` | `inventory: retire` |
| `inventario: reactivación` | `inventory: reactivate` |
| `inventario: borrado` | `inventory: delete` |
| `inventario: aprobación` | `inventory: approve` |
| `inventario: reemplazo` | `inventory: replace` |
| `inventario: enlace` | `inventory: link` |
| `inventario: diagrama` | `inventory: diagram` |
| `inventario: contraseña de cámara` | `inventory: camera password` |
| `inventario: deshacer` | `inventory: undo` |
| `inventario: importación` | `inventory: import` |
| `importar historial` | `import history` |
| `exportar bitácora` | `export audit log` |
| `reanclar bitácora` | `reanchor audit log` |
| `despliegue` | `deployment` |
| `descargarRespaldo` | `downloadBackup` |
| `borrarRespaldo` | `deleteBackup` |
| `crearUsuario` | `createUser` |
| `editarUsuario` | `editUser` |
| `borrarUsuario` | `deleteUser` |
| `crearLlavePared` | `createWallKey` |
| `revocarLlavePared` | `revokeWallKey` |
| `plan: aplicar` | `plan: apply` |
| `plan: deshacer` | `plan: undo` |
| `auditoría: silenciar` | `audit: silence` |
| `auditoría: oír` | `audit: unsilence` |
| `plan: prender` | `plan: enable` |
| `aplicarPlan` | `applyPlan` |
| `prenderPlan` | `enablePlanPort` |
| `deshacerPlan` | `undoPlan` |
| `plan: regresar` | `plan: revert` |
| `plan: dar por bueno` | `plan: accept` |
| `regresarPlan` | `revertPlan` |
| `darPorBueno` | `acceptPlan` |
| `programar` | `scheduleChange` |
| `programada: crear` | `scheduled change: create` |
| `programada: cancelar` | `scheduled change: cancel` |
| `programada: confirmar` | `scheduled change: confirm` |
| `programada: no se hizo` | `scheduled change: not done` |
| `pared: panel` | `wall: panel` |
| `cambiarBloqueoWifi` | `changeWifiBlock` |
| `wifi: bloquear` | `wifi: block` |
| `wifi: desbloquear` | `wifi: unblock` |
| `wifi: huella del controlador` | `wifi: controller fingerprint` |
| `crearAgente` | `createAgent` |
| `rotarAgente` | `rotateAgent` |
| `revocarAgente` | `revokeAgent` |
| `agente: alta` | `agent: enroll` |
| `agente: rotar` | `agent: rotate` |
| `agente: revocar` | `agent: revoke` |
| `exportar` | `export` |
| `importar` | `import` |
| `confirmarProgramada` | `confirmScheduledChange` |
| `editarEquipo` | `editDevice` |

### text data names (74)

| Spanish | English |
|---|---|
| `motivo` | `reason` |
| `puerto` | `port` |
| `accion` | `action` |
| `aviso` | `warning` |
| `n` | `n` |
| `vlan` | `vlan` |
| `restante` | `remaining` |
| `codigo` | `code` |
| `mac` | `mac` |
| `de` | `from` |
| `ip` | `ip` |
| `ap` | `ap` |
| `campo` | `field` |
| `tipo` | `type` |
| `icono` | `icon` |
| `piso` | `floor` |
| `regla` | `rule` |
| `minimo` | `min` |
| `maximo` | `max` |
| `cuando` | `when` |
| `renglon` | `line` |
| `mb` | `mb` |
| `mbps` | `mbps` |
| `canal` | `channel` |
| `pct` | `pct` |
| `ssid` | `ssid` |
| `dbm` | `dbm` |
| `espera` | `wait` |
| `debe` | `must` |
| `pais` | `country` |
| `dominio` | `domain` |
| `aps` | `aps` |
| `caidos` | `down` |
| `puertos` | `ports` |
| `equipo` | `device` |
| `quien` | `who` |
| `emisor` | `sender` |
| `desde` | `since` |
| `antes` | `before` |
| `despues` | `after` |
| `valor` | `value` |
| `pares` | `pairs` |
| `indice` | `index` |
| `detalle` | `detail` |
| `descripcion` | `description` |
| `donde` | `where` |
| `ajenos` | `foreign` |
| `descartados` | `dropped` |
| `conector` | `connector` |
| `kb` | `kb` |
| `tope` | `limit` |
| `hace` | `ago` |
| `macs` | `macs` |
| `ahora` | `now` |
| `respaldo` | `backup` |
| `vista` | `view` |
| `vecino` | `neighbor` |
| `a` | `to` |
| `resumen` | `summary` |
| `plantilla` | `template` |
| `que` | `what` |
| `pieza` | `piece` |
| `unidad` | `unit` |
| `faltan` | `missing` |
| `nombre` | `name` |
| `libre` | `free` |
| `nombres` | `names` |
| `por` | `via` |
| `clave` | `key` |
| `formato` | `format` |
| `version` | `version` |
| `esta` | `current` |
| `segundos` | `seconds` |
| `secretos` | `secrets` |

### text data types (13)

| Spanish | English |
|---|---|
| `cadena` | `string` |
| `puerto` | `port` |
| `accion` | `action` |
| `entero` | `integer` |
| `segundos` | `seconds` |
| `mac` | `mac` |
| `ip` | `ip` |
| `campo` | `field` |
| `momento` | `moment` |
| `texto` | `text` |
| `puertos` | `ports` |
| `cadenas` | `chains` |
| `pares` | `pairs` |

### text keys (743)

Only the keys change; the texts stay (English canonical, Spanish translation). Each key segment is translated on its own.

| Spanish | English |
|---|---|
| `error.ejecutor.sin_leer` | `error.executor.not_read` |
| `error.ejecutor.no_contesta` | `error.executor.not_answering` |
| `error.ejecutor.no_reconoce` | `error.executor.not_recognized` |
| `error.ejecutor.no_se_sabe` | `error.executor.unknown` |
| `error.ejecutor.luz_no_se_sabe` | `error.executor.light_unknown` |
| `error.ejecutor.protegidos` | `error.executor.protected` |
| `error.ejecutor.sin_anotar` | `error.executor.not_recorded` |
| `error.ejecutor.sin_pin` | `error.executor.no_pin` |
| `error.accion.no_existe` | `error.action.not_found` |
| `error.accion.origen` | `error.action.origin` |
| `error.accion.desconocida` | `error.action.unknown` |
| `error.accion.guardar_sin_puerto` | `error.action.save_without_port` |
| `error.accion.falta_puerto` | `error.action.missing_port` |
| `error.accion.puerto_inexistente` | `error.action.port_not_found` |
| `error.accion.protegido` | `error.action.protected` |
| `error.accion.vpn` | `error.action.vpn` |
| `error.accion.sin_poe` | `error.action.no_poe` |
| `error.accion.descripcion` | `error.action.description` |
| `error.accion.vlan_invalida` | `error.action.invalid_vlan` |
| `error.accion.troncal` | `error.action.trunk` |
| `error.accion.vlan_no_existe` | `error.action.vlan_not_found` |
| `error.accion.confirmar` | `error.action.confirm` |
| `error.accion.falta_id` | `error.action.missing_id` |
| `error.accion.ocupado` | `error.action.busy` |
| `error.accion.ocupado_con` | `error.action.busy_with` |
| `error.accion.ocupado_con_switch` | `error.action.busy_with_switch` |
| `error.accion.ocupado_de_mas` | `error.action.too_busy` |
| `error.accion.ocupado_de_mas_switch` | `error.action.too_busy_switch` |
| `error.switch.no_contesta` | `error.switch.not_answering` |
| `error.aparato.no_contesta` | `error.device.not_answering` |
| `error.switch.copia_cual` | `error.switch.which_copy` |
| `error.switch.copia_ocupada` | `error.switch.copy_busy` |
| `error.switch.copia` | `error.switch.copy` |
| `error.switch.sin_tftp` | `error.switch.no_tftp` |
| `error.pin.bloqueado` | `error.pin.blocked` |
| `error.pin.incorrecto` | `error.pin.wrong` |
| `error.pin.falta` | `error.pin.missing` |
| `error.bambu.sin_portada` | `error.bambu.no_cover` |
| `error.bambu.sin_portada_nube` | `error.bambu.no_cloud_cover` |
| `error.bambu.ilegible` | `error.bambu.unreadable` |
| `error.bambu.servidor` | `error.bambu.server` |
| `error.bambu.no_png` | `error.bambu.not_png` |
| `error.bambu.direccion` | `error.bambu.address` |
| `error.bambu.no_contesta` | `error.bambu.not_answering` |
| `error.bambu.respondio` | `error.bambu.replied` |
| `error.bambu.cortada` | `error.bambu.cut_off` |
| `error.bambu.rechazada` | `error.bambu.rejected` |
| `error.bambu.sin_ejecutor` | `error.bambu.no_executor` |
| `error.bambu.sin_configurar` | `error.bambu.not_configured` |
| `error.bambu.luz_ocupada` | `error.bambu.light_busy` |
| `error.bambu.luz_negada` | `error.bambu.light_denied` |
| `error.bambu.desconectada` | `error.bambu.disconnected` |
| `error.bambu.otro` | `error.bambu.other` |
| `error.equipo.no_existe` | `error.device.not_found` |
| `error.equipo.ya_no_existe` | `error.device.no_longer_exists` |
| `error.equipo.no_hay_impresora3d` | `error.device.no_printer3d` |
| `error.equipo.no_hay_impresora` | `error.device.no_printer` |
| `error.equipo.no_hay_router` | `error.device.no_router` |
| `error.equipo.mac_repetida` | `error.device.duplicate_mac` |
| `error.equipo.ip_repetida` | `error.device.duplicate_ip` |
| `error.equipo.ap_repetido` | `error.device.duplicate_ap` |
| `error.equipo.demasiados` | `error.device.too_many` |
| `error.equipo.pasaria` | `error.device.would_exceed` |
| `error.equipo.revision` | `error.device.revision` |
| `error.equipo.sin_lugar` | `error.device.no_location` |
| `error.equipo.ya_retirado` | `error.device.already_retired` |
| `error.equipo.no_retirado` | `error.device.not_retired` |
| `error.equipo.confirmacion` | `error.device.confirmation` |
| `error.equipo.aprobar` | `error.device.approve` |
| `error.equipo.mac_invalida` | `error.device.invalid_mac` |
| `error.equipo.mac_invalida_cual` | `error.device.invalid_mac_which` |
| `error.equipo.mac_invalida_o_repetida` | `error.device.invalid_or_duplicate_mac` |
| `error.equipo.no_visto` | `error.device.not_seen` |
| `error.equipo.no_en_uso` | `error.device.not_in_use` |
| `error.equipo.mismo` | `error.device.same` |
| `error.equipo.hasta` | `error.device.until` |
| `error.equipo.control` | `error.device.control` |
| `error.equipo.tipo` | `error.device.type` |
| `error.equipo.icono` | `error.device.icon` |
| `error.equipo.interfaces` | `error.device.interfaces` |
| `error.equipo.modo_ip` | `error.device.ip_mode` |
| `error.equipo.ip_esperada` | `error.device.expected_ip` |
| `error.equipo.ip_invalida` | `error.device.invalid_ip` |
| `error.equipo.flujos` | `error.device.streams` |
| `error.equipo.flujo` | `error.device.stream` |
| `error.equipo.flujo_repetido` | `error.device.duplicate_stream` |
| `error.equipo.piso` | `error.device.floor` |
| `error.equipo.coordenada` | `error.device.coordinate` |
| `error.equipo.etiqueta` | `error.device.label` |
| `error.equipo.angulo` | `error.device.angle` |
| `error.equipo.vigilancia` | `error.device.monitoring` |
| `error.equipo.vigilancia_puerto` | `error.device.monitoring_port` |
| `error.equipo.regla` | `error.device.rule` |
| `error.equipo.sin_video` | `error.device.no_video` |
| `error.equipo.secreto` | `error.device.secret` |
| `error.equipo.nunca_visto` | `error.device.never_seen` |
| `error.inventario.no_vacio` | `error.inventory.not_empty` |
| `error.inventario.red` | `error.inventory.network` |
| `error.inventario.sin_importar` | `error.inventory.not_imported` |
| `error.historial.no_existe` | `error.history.not_found` |
| `error.historial.ya_deshecha` | `error.history.already_undone` |
| `error.historial.cambio_despues` | `error.history.later_change` |
| `error.enlace.no_existe` | `error.link.not_found` |
| `error.enlace.extremo_no_existe` | `error.link.end_not_found` |
| `error.enlace.tipo` | `error.link.type` |
| `error.enlace.distintos` | `error.link.different` |
| `error.enlace.extremo` | `error.link.end` |
| `error.enlace.puerto` | `error.link.port` |
| `error.enlace.repetido` | `error.link.repeated` |
| `error.diagrama.no_existe` | `error.diagram.not_found` |
| `error.diagrama.revision` | `error.diagram.revision` |
| `error.diagrama.grupos` | `error.diagram.groups` |
| `error.diagrama.grupo` | `error.diagram.group` |
| `error.diagrama.nodo` | `error.diagram.node` |
| `error.plano.piso` | `error.floorPlan.floor` |
| `error.respaldo.equipo` | `error.backup.device` |
| `error.respaldo.no_existe` | `error.backup.not_found` |
| `error.respaldo.danado` | `error.backup.damaged` |
| `error.respaldo.a_mano` | `error.backup.manual` |
| `error.respaldo.ocupado` | `error.backup.busy` |
| `error.respaldo.incompleta_sin_guardar` | `error.backup.incomplete_unsaved` |
| `error.respaldo.incompleta` | `error.backup.incomplete` |
| `error.respaldo.automatico` | `error.backup.automatic` |
| `error.respaldo.tamano` | `error.backup.size` |
| `error.respaldo.archivo` | `error.backup.file` |
| `error.respaldo.binario` | `error.backup.binary` |
| `error.respaldo.no_se_lee` | `error.backup.unreadable` |
| `error.respaldo.solo_switch` | `error.backup.switch_only` |
| `error.respaldo.puerto` | `error.backup.port` |
| `error.respaldo.solo_admin` | `error.backup.admin_only` |
| `error.recolector.no_contesta` | `error.collector.not_answering` |
| `error.recolector.secreto` | `error.collector.secret` |
| `error.recolector.ewc` | `error.collector.ewc` |
| `error.recolector.ewc_ocupado` | `error.collector.ewc_busy` |
| `error.recolector.otro` | `error.collector.other` |
| `error.sin_datos.red` | `error.no_data.network` |
| `error.sin_datos.wifi` | `error.no_data.wifi` |
| `error.wifi.no_visto` | `error.wifi.not_seen` |
| `error.sin_datos.switch` | `error.no_data.switch` |
| `error.sin_datos.vecinas` | `error.no_data.neighbors` |
| `error.sin_datos.internet` | `error.no_data.internet` |
| `error.sin_datos.host` | `error.no_data.host` |
| `error.sin_datos.impresora` | `error.no_data.printer` |
| `error.sin_datos.impresora3d` | `error.no_data.printer3d` |
| `error.camara.no_lista` | `error.camera.not_ready` |
| `error.camara.no_existe` | `error.camera.not_found` |
| `error.red.puerto` | `error.network.port` |
| `error.operacion.cuando` | `error.operations.when` |
| `error.operacion.metrica` | `error.operations.metric` |
| `error.peticion.cursor` | `error.request.cursor` |
| `error.sesion.entra` | `error.session.login` |
| `error.sesion.credencial` | `error.session.credential` |
| `error.sesion.llave` | `error.session.key` |
| `error.sesion.demasiados` | `error.session.too_many` |
| `error.sesion.solo_lectura` | `error.session.read_only` |
| `error.sesion.pantallas` | `error.session.screens` |
| `error.cuenta.usuario` | `error.account.user` |
| `error.cuenta.nombre` | `error.account.name` |
| `error.cuenta.rol` | `error.account.role` |
| `error.cuenta.contrasena` | `error.account.password` |
| `error.cuenta.no_existe` | `error.account.not_found` |
| `error.cuenta.falta_contrasena` | `error.account.missing_password` |
| `error.cuenta.repetido` | `error.account.repeated` |
| `error.cuenta.ultimo_admin` | `error.account.last_admin` |
| `error.peticion.no_existe` | `error.request.not_found` |
| `error.peticion.host` | `error.request.host` |
| `error.peticion.origen` | `error.request.origin` |
| `error.peticion.demasiadas` | `error.request.too_many` |
| `error.peticion.sin_cuerpo` | `error.request.no_body` |
| `error.peticion.solo_json` | `error.request.json_only` |
| `error.peticion.muy_grande` | `error.request.too_large` |
| `error.peticion.forma` | `error.request.shape` |
| `error.peticion.no_cumple` | `error.request.invalid` |
| `error.peticion.campo` | `error.request.field` |
| `error.peticion.tardo` | `error.request.timeout` |
| `error.peticion.interno` | `error.request.internal` |
| `error.video.direccion` | `error.video.address` |
| `error.video.vencido` | `error.video.expired` |
| `hallazgo.copias.que` | `finding.archives.what` |
| `hallazgo.copias.revisar` | `finding.archives.review` |
| `hallazgo.copias.revisar_cuando` | `finding.archives.review_when` |
| `hallazgo.filtro.que` | `finding.filter.what` |
| `hallazgo.filtro.revisar` | `finding.filter.review` |
| `hallazgo.filtro.revisar_cuando` | `finding.filter.review_when` |
| `hallazgo.objeto.filtro` | `finding.object.filter` |
| `hallazgo.bitacora.que` | `finding.auditLog.what` |
| `hallazgo.bitacora.revisar` | `finding.auditLog.review` |
| `hallazgo.bitacora_grande.que` | `finding.large_audit_log.what` |
| `hallazgo.bitacora_grande.revisar` | `finding.large_audit_log.review` |
| `hallazgo.puerto_lento.que` | `finding.slow_port.what` |
| `hallazgo.puerto_lento.revisar` | `finding.slow_port.review` |
| `hallazgo.half_duplex.que` | `finding.half_duplex.what` |
| `hallazgo.half_duplex.revisar` | `finding.half_duplex.review` |
| `hallazgo.macs_tope.que` | `finding.mac_limit.what` |
| `hallazgo.macs_tope.revisar` | `finding.mac_limit.review` |
| `hallazgo.config_topado.que` | `finding.config_capped.what` |
| `hallazgo.config_topado.revisar` | `finding.config_capped.review` |
| `hallazgo.poe_falla.que` | `finding.poe_failure.what` |
| `hallazgo.poe_falla.revisar` | `finding.poe_failure.review` |
| `hallazgo.errores.que` | `finding.errors.what` |
| `hallazgo.errores.revisar` | `finding.errors.review` |
| `hallazgo.descartes.que` | `finding.discards.what` |
| `hallazgo.descartes.revisar` | `finding.discards.review` |
| `hallazgo.caidas.que` | `finding.outages.what` |
| `hallazgo.caidas.revisar` | `finding.outages.review` |
| `hallazgo.radio_apagada.que` | `finding.radio_off.what` |
| `hallazgo.radio_apagada.revisar` | `finding.radio_off.review` |
| `hallazgo.radio_apagada.motivo_que` | `finding.radio_off.reason_what` |
| `hallazgo.radio_apagada.motivo_revisar` | `finding.radio_off.reason_review` |
| `hallazgo.canal_lleno.que` | `finding.channel_full.what` |
| `hallazgo.canal_lleno.sin_datos_que` | `finding.channel_full.no_data_what` |
| `hallazgo.canal_lleno.revisar` | `finding.channel_full.review` |
| `hallazgo.pegado_24.que` | `finding.stuck_24.what` |
| `hallazgo.pegado_24.revisar` | `finding.stuck_24.review` |
| `hallazgo.mala_senal.que` | `finding.bad_signal.what` |
| `hallazgo.mala_senal.revisar` | `finding.bad_signal.review` |
| `hallazgo.saltos.que` | `finding.hops.what` |
| `hallazgo.saltos.fijo_que` | `finding.hops.fixed_what` |
| `hallazgo.saltos.revisar` | `finding.hops.review` |
| `hallazgo.reconexiones.que` | `finding.reconnections.what` |
| `hallazgo.reconexiones.revisar` | `finding.reconnections.review` |
| `hallazgo.respaldo.sin_tftp_que` | `finding.backup.no_tftp_what` |
| `hallazgo.respaldo.sin_tftp_revisar` | `finding.backup.no_tftp_review` |
| `hallazgo.respaldo.fallo_que` | `finding.backup.failed_what` |
| `hallazgo.respaldo.fallo_revisar` | `finding.backup.failed_review` |
| `hallazgo.protegidos.que` | `finding.protected.what` |
| `hallazgo.protegidos.revisar` | `finding.protected.review` |
| `hallazgo.ip_distinta.que` | `finding.different_ip.what` |
| `hallazgo.ip_distinta.revisar` | `finding.different_ip.review` |
| `hallazgo.mac_cambiada.que` | `finding.mac_changed.what` |
| `hallazgo.mac_cambiada.revisar` | `finding.mac_changed.review` |
| `hallazgo.objeto.copias` | `finding.object.archives` |
| `hallazgo.objeto.bitacora` | `finding.object.auditLog` |
| `hallazgo.objeto.protegidos` | `finding.object.protected` |
| `radio.dominio` | `radio.domain` |
| `incidente.switch.titulo` | `incident.switch.title` |
| `incidente.switch.porque` | `incident.switch.why` |
| `incidente.cambio.titulo` | `incident.change.title` |
| `incidente.cambio.porque` | `incident.change.why` |
| `incidente.ap.titulo` | `incident.ap.title` |
| `incidente.ap.porque` | `incident.ap.why` |
| `incidente.luz.titulo` | `incident.light.title` |
| `incidente.luz.porque` | `incident.light.why` |
| `incidente.puerto.titulo` | `incident.port.title` |
| `incidente.puerto.porque` | `incident.port.why` |
| `incidente.varios.titulo` | `incident.several.title` |
| `incidente.varios.porque` | `incident.several.why` |
| `incidente.fijos.titulo` | `incident.fixed.title` |
| `incidente.fijos.porque` | `incident.fixed.why` |
| `incidente.internet.titulo` | `incident.internet.title` |
| `incidente.internet.porque` | `incident.internet.why` |
| `incidente.ap_fuera.titulo` | `incident.ap_away.title` |
| `incidente.ap_fuera.porque` | `incident.ap_away.why` |
| `incidente.rebotes` | `incident.flaps` |
| `incidente.linea.enlace_arriba` | `incident.timeline.link_up` |
| `incidente.linea.enlace_abajo` | `incident.timeline.link_down` |
| `incidente.linea.switch` | `incident.timeline.switch` |
| `incidente.linea.ap_fuera` | `incident.timeline.ap_away` |
| `incidente.linea.internet` | `incident.timeline.internet` |
| `incidente.linea.volvio` | `incident.timeline.came_back` |
| `incidente.linea.se_fue` | `incident.timeline.went_away` |
| `incidente.linea.config` | `incident.timeline.config` |
| `incidente.linea.config_desde` | `incident.timeline.config_since` |
| `incidente.linea.config_alguien` | `incident.timeline.config_by_someone` |
| `incidente.linea.accion` | `incident.timeline.action` |
| `accion.estado.arriba` | `action.state.up` |
| `accion.estado.apagado` | `action.state.off` |
| `accion.estado.prendido` | `action.state.on` |
| `accion.estado.sin_enlace` | `action.state.no_link` |
| `accion.cambio` | `action.change` |
| `accion.cambio_valor` | `action.change_value` |
| `accion.cambio_de_vacia` | `action.change_from_empty` |
| `accion.cambio_a_vacia` | `action.change_to_empty` |
| `accion.ya_estaba` | `action.already_set` |
| `accion.ya_estaba_valor` | `action.already_set_value` |
| `accion.ya_estaba_vacia` | `action.already_set_empty` |
| `accion.reiniciado` | `action.restarted` |
| `accion.sin_enlace_como_antes` | `action.no_link_as_before` |
| `accion.guardada` | `action.saved` |
| `accion.cable` | `action.cable` |
| `accion.fallo.interno` | `action.failed.internal` |
| `accion.fallo.equipo` | `action.failed.device` |
| `accion.fallo.rechazado` | `action.failed.rejected` |
| `accion.fallo.reinicio` | `action.failed.restart` |
| `accion.fallo.no_sabe` | `action.failed.outcome_unknown` |
| `accion.fallo.no_quedo` | `action.failed.not_applied` |
| `accion.fallo.indice` | `action.failed.index` |
| `accion.fallo.sin_comprobar` | `action.failed.unchecked` |
| `accion.fallo.apagado` | `action.failed.off` |
| `accion.fallo.desconocido` | `action.failed.state_unknown` |
| `accion.fallo.quedo_abajo` | `action.failed.stayed_down` |
| `accion.fallo.no_volvio` | `action.failed.did_not_come_back` |
| `accion.fallo.poe_apagado` | `action.failed.poe_off` |
| `accion.fallo.no_apago` | `action.failed.did_not_turn_off` |
| `accion.fallo.cable_tiempo` | `action.failed.cable_timeout` |
| `accion.fallo.cable_recursos` | `action.failed.cable_resources` |
| `accion.fallo.cable_interno` | `action.failed.cable_internal` |
| `accion.fallo.cable_corriendo` | `action.failed.cable_running` |
| `accion.fallo.cable_apagado` | `action.failed.cable_off` |
| `accion.fallo.cable_no_pudo` | `action.failed.cable_failed` |
| `accion.fallo.cable_sin_resultado` | `action.failed.cable_no_result` |
| `accion.fallo.guardar` | `action.failed.save` |
| `accion.fallo.guardar_tiempo` | `action.failed.save_timeout` |
| `lugar.ap` | `location.ap` |
| `lugar.ap_detalle` | `location.ap_detail` |
| `lugar.switch` | `location.switch` |
| `lugar.switch_descripcion` | `location.switch_description` |
| `lugar.switch_detras` | `location.behind_switch` |
| `lugar.no_esta` | `location.absent` |
| `lugar.fuera` | `location.outside` |
| `lugar.wifi_tplink` | `location.wifi_tplink` |
| `lugar.tplink` | `location.tplink` |
| `tplink.sin_senal` | `tplink.no_signal` |
| `fuente.sondas.puerta` | `source.probes.gateway` |
| `fuente.syslog.descartados` | `source.syslog.dropped` |
| `fuente.sondas.nada` | `source.probes.nothing` |
| `tplink.ocupado` | `tplink.busy` |
| `tplink.bloqueado` | `tplink.blocked` |
| `tplink.contrasena` | `tplink.password` |
| `tplink.sesion_propia` | `tplink.own_session` |
| `error.bloqueo.solo_cisco` | `error.block.cisco_only` |
| `error.diagrama.solo_comunes` | `error.diagram.common_only` |
| `hallazgo.conector_cerca_tope.que` | `finding.connector_near_limit.what` |
| `hallazgo.conector_cerca_tope.revisar` | `finding.connector_near_limit.review` |
| `diagrama.grupo.comunes` | `diagram.group.common` |
| `tplink.rechazo` | `tplink.rejection` |
| `hallazgo.tplink_bloqueado.que` | `finding.tplink_blocked.what` |
| `hallazgo.tplink_bloqueado.revisar` | `finding.tplink_blocked.review` |
| `hallazgo.tplink_contrasena.que` | `finding.tplink_password.what` |
| `hallazgo.tplink_contrasena.revisar` | `finding.tplink_password.review` |
| `hallazgo.tplink_rechazo.que` | `finding.tplink_rejection.what` |
| `hallazgo.tplink_rechazo.revisar` | `finding.tplink_rejection.review` |
| `lugar.visto_hace` | `location.seen_ago` |
| `direccion.se_ve` | `address.visible` |
| `direccion.se_vio` | `address.was_seen` |
| `direccion.se_vio_hace` | `address.seen_ago` |
| `direccion.la_usa` | `address.used_by` |
| `direccion.la_usan_dos` | `address.used_by_two` |
| `direccion.no_se_ve` | `address.not_visible` |
| `plan.hereda.nombre` | `plan.inherits.name` |
| `plan.hereda.tipo` | `plan.inherits.type` |
| `plan.hereda.notas` | `plan.inherits.notes` |
| `plan.hereda.vigilancia` | `plan.inherits.monitoring` |
| `plan.hereda.lugar` | `plan.inherits.location` |
| `plan.hereda.presencia` | `plan.inherits.presence` |
| `plan.hereda.video` | `plan.inherits.video` |
| `plan.hereda.enlaces` | `plan.inherits.links` |
| `plan.paso.ip` | `plan.step.ip` |
| `plan.paso.lugar_distinto` | `plan.step.different_location` |
| `plan.paso.lugar` | `plan.step.location` |
| `plan.paso.video` | `plan.step.video` |
| `plan.paso.mac_privada` | `plan.step.private_mac` |
| `accion.sin_pin` | `action.no_pin` |
| `respaldo.equipo.switch` | `backup.device.switch` |
| `respaldo.equipo.ewc` | `backup.device.ewc` |
| `respaldo.equipo.modem` | `backup.device.modem` |
| `respaldo.equipo.tplink` | `backup.device.tplink` |
| `respaldo.equipo.dvr` | `backup.device.dvr` |
| `respaldo.equipo.otro` | `backup.device.other` |
| `tarea.respaldo.guardado` | `task.backup.saved` |
| `tarea.respaldo.sin_cambios` | `task.backup.no_changes` |
| `tarea.leida` | `task.read` |
| `tarea.luz.encendida` | `task.light.on` |
| `tarea.luz.apagada` | `task.light.off` |
| `plantilla.renglon.descripcion` | `template.line.description` |
| `plantilla.renglon.modo` | `template.line.mode` |
| `plantilla.renglon.vlan` | `template.line.vlan` |
| `plantilla.renglon.negociar` | `template.line.negotiate` |
| `plantilla.renglon.poe` | `template.line.poe` |
| `plantilla.renglon.tormenta` | `template.line.storm` |
| `plantilla.renglon.portfast` | `template.line.portfast` |
| `plantilla.renglon.bpduguard` | `template.line.bpduguard` |
| `plantilla.renglon.prender` | `template.line.on` |
| `accion.limitada.rechazada` | `action.limited.rejected` |
| `accion.limitada.sin_comprobar` | `action.limited.unchecked` |
| `accion.no_aplica.protegido` | `action.not_applicable.protected` |
| `accion.no_aplica.sin_poe` | `action.not_applicable.no_poe` |
| `accion.no_aplica.troncal` | `action.not_applicable.trunk` |
| `accion.no_aplica.ya_apagado` | `action.not_applicable.already_off` |
| `accion.no_aplica.ya_prendido` | `action.not_applicable.already_on` |
| `accion.no_aplica.puerto_apagado` | `action.not_applicable.port_off` |
| `accion.no_aplica.poe_ya_apagado` | `action.not_applicable.poe_already_off` |
| `accion.no_aplica.poe_ya_prendido` | `action.not_applicable.poe_already_on` |
| `accion.no_aplica.rechazada` | `action.not_applicable.rejected` |
| `plantilla.ap.nombre` | `template.ap.name` |
| `plantilla.pc.nombre` | `template.pc.name` |
| `error.plan.puerto` | `error.plan.port` |
| `error.plan.no_existe` | `error.plan.not_found` |
| `error.plan.cambio` | `error.plan.change` |
| `error.plan.sin_config` | `error.plan.no_config` |
| `error.plan.sin_puerto` | `error.plan.no_port` |
| `error.plan.variable` | `error.plan.variable` |
| `error.plan.nada` | `error.plan.nothing` |
| `error.plan.falta_comprobar` | `error.plan.missing_check` |
| `error.plan.sin_deshacer` | `error.plan.no_undo` |
| `planpuerto.aviso.vieja` | `portPlan.warning.old` |
| `planpuerto.aviso.sin_guardar` | `portPlan.warning.unsaved` |
| `planpuerto.aviso.vecino` | `portPlan.warning.neighbor` |
| `planpuerto.aviso.sin_vecino` | `portPlan.warning.no_neighbor` |
| `planpuerto.aviso.corta` | `portPlan.warning.cuts` |
| `planpuerto.aviso.comprobar` | `portPlan.warning.check` |
| `planpuerto.aviso.energia` | `portPlan.warning.power` |
| `planpuerto.aviso.prender_aparte` | `portPlan.warning.enable_separately` |
| `planpuerto.motivo.heredado` | `portPlan.reason.inherited` |
| `planpuerto.motivo.nada_hecho` | `portPlan.reason.nothing_done` |
| `planpuerto.motivo.ya_prendido` | `portPlan.reason.already_on` |
| `planpuerto.motivo.nada_pegado` | `portPlan.reason.nothing_applied` |
| `planpuerto.motivo.corre` | `portPlan.reason.running` |
| `planpuerto.motivo.deshecho` | `portPlan.reason.undone` |
| `planpuerto.motivo.cambio` | `portPlan.reason.change` |
| `planpuerto.motivo.protegido` | `portPlan.reason.protected` |
| `planpuerto.motivo.prohibido` | `portPlan.reason.forbidden` |
| `planestado.falta_prender` | `planState.enable_pending` |
| `planestado.falta_pegar` | `planState.apply_pending` |
| `planestado.revisar.cortado` | `planState.review.cut` |
| `planestado.revisar.sin_contestar` | `planState.review.no_answer` |
| `planestado.deshecha.sin_contestar` | `planState.undone.no_answer` |
| `planestado.deshecha.sin_anotar` | `planState.undone.not_recorded` |
| `planestado.sin_tocar` | `planState.untouched` |
| `planpuerto.motivo.cerrado` | `portPlan.reason.closed` |
| `planpuerto.motivo.sin_resolver` | `portPlan.reason.unresolved` |
| `planpuerto.motivo.nada_que_regresar` | `portPlan.reason.nothing_to_revert` |
| `error.plan.sin_vivo` | `error.plan.not_live` |
| `planestado.revisar.indice` | `planState.review.index` |
| `error.plan.sin_cerrar` | `error.plan.not_closed` |
| `error.plan.no_reconozco` | `error.plan.not_recognized` |
| `planestado.hecha` | `planState.done` |
| `planestado.regresada` | `planState.reverted` |
| `planestado.deshecha.no_quedo` | `planState.undone.not_applied` |
| `planestado.deshecha.vecino` | `planState.undone.neighbor` |
| `planestado.fallo` | `planState.failed` |
| `linea.motivo.sin_syslog` | `timeline.reason.no_syslog` |
| `linea.motivo.sin_leer` | `timeline.reason.not_read` |
| `linea.accion_fallo` | `timeline.action_failed` |
| `linea.motivo.sin_probar` | `timeline.reason.not_tested` |
| `linea.motivo.varios` | `timeline.reason.several` |
| `linea.motivo.sin_respaldo` | `timeline.reason.no_backup` |
| `linea.motivo.no_lo_dice` | `timeline.reason.not_stated` |
| `linea.enlazado.puerto` | `timeline.linked.port` |
| `linea.enlazado.inventario` | `timeline.linked.inventory` |
| `linea.accion` | `timeline.action` |
| `linea.plan` | `timeline.plan` |
| `linea.guardado` | `timeline.saved` |
| `linea.sesion_alguien` | `timeline.session_by_someone` |
| `linea.igual` | `timeline.same` |
| `linea.cambio` | `timeline.change` |
| `linea.uno_de` | `timeline.one_of` |
| `linea.no_se_sabe` | `timeline.unknown` |
| `auditoria.motivo.sin_respaldo` | `audit.reason.no_backup` |
| `auditoria.motivo.nada_revisado` | `audit.reason.nothing_reviewed` |
| `auditoria.motivo.fabrica` | `audit.reason.factory` |
| `auditoria.motivo.dos_respaldos` | `audit.reason.two_backups` |
| `auditoria.motivo.no_reconocido` | `audit.reason.not_recognized` |
| `auditoria.motivo.no_se_ve` | `audit.reason.not_visible` |
| `error.auditoria.no_existe` | `error.audit.not_found` |
| `auditoria.s1.titulo` | `audit.s1.title` |
| `auditoria.s1.porque` | `audit.s1.why` |
| `auditoria.s2.titulo` | `audit.s2.title` |
| `auditoria.s2.porque` | `audit.s2.why` |
| `auditoria.s3.titulo` | `audit.s3.title` |
| `auditoria.s3.porque` | `audit.s3.why` |
| `auditoria.s4.titulo` | `audit.s4.title` |
| `auditoria.s4.porque` | `audit.s4.why` |
| `auditoria.s5.titulo` | `audit.s5.title` |
| `auditoria.s5.porque` | `audit.s5.why` |
| `auditoria.s6.titulo` | `audit.s6.title` |
| `auditoria.s6.porque` | `audit.s6.why` |
| `auditoria.s7.titulo` | `audit.s7.title` |
| `auditoria.s7.porque` | `audit.s7.why` |
| `auditoria.s8.titulo` | `audit.s8.title` |
| `auditoria.s8.porque` | `audit.s8.why` |
| `auditoria.s9.titulo` | `audit.s9.title` |
| `auditoria.s9.porque` | `audit.s9.why` |
| `auditoria.s10.titulo` | `audit.s10.title` |
| `auditoria.s10.porque` | `audit.s10.why` |
| `auditoria.s11.titulo` | `audit.s11.title` |
| `auditoria.s11.porque` | `audit.s11.why` |
| `auditoria.s12.titulo` | `audit.s12.title` |
| `auditoria.s12.porque` | `audit.s12.why` |
| `auditoria.s13.titulo` | `audit.s13.title` |
| `auditoria.s13.porque` | `audit.s13.why` |
| `auditoria.s14.titulo` | `audit.s14.title` |
| `auditoria.s14.porque` | `audit.s14.why` |
| `auditoria.s15.titulo` | `audit.s15.title` |
| `auditoria.s15.porque` | `audit.s15.why` |
| `auditoria.s16.titulo` | `audit.s16.title` |
| `auditoria.s16.porque` | `audit.s16.why` |
| `auditoria.s17.titulo` | `audit.s17.title` |
| `auditoria.s17.porque` | `audit.s17.why` |
| `auditoria.s18.titulo` | `audit.s18.title` |
| `auditoria.s18.porque` | `audit.s18.why` |
| `auditoria.s19.titulo` | `audit.s19.title` |
| `auditoria.s19.porque` | `audit.s19.why` |
| `auditoria.s20.titulo` | `audit.s20.title` |
| `auditoria.s20.porque` | `audit.s20.why` |
| `auditoria.s21.titulo` | `audit.s21.title` |
| `auditoria.s21.porque` | `audit.s21.why` |
| `auditoria.s22.titulo` | `audit.s22.title` |
| `auditoria.s22.porque` | `audit.s22.why` |
| `auditoria.s23.titulo` | `audit.s23.title` |
| `auditoria.s23.porque` | `audit.s23.why` |
| `auditoria.s24.titulo` | `audit.s24.title` |
| `auditoria.s24.porque` | `audit.s24.why` |
| `error.panel.no_existe` | `error.panel.not_found` |
| `error.panel.revision` | `error.panel.revision` |
| `error.panel.tope` | `error.panel.limit` |
| `error.panel.orden` | `error.panel.order` |
| `error.panel.pieza` | `error.panel.piece` |
| `error.panel.repetida` | `error.panel.repeated` |
| `error.panel.grande` | `error.panel.large` |
| `error.programada.no_existe` | `error.scheduledChange.not_found` |
| `error.programada.puerto` | `error.scheduledChange.port` |
| `error.programada.pasada` | `error.scheduledChange.past` |
| `error.programada.cuando` | `error.scheduledChange.when` |
| `error.programada.lejos` | `error.scheduledChange.far` |
| `error.programada.tope` | `error.scheduledChange.limit` |
| `error.programada.igual` | `error.scheduledChange.same` |
| `error.programada.reloj` | `error.scheduledChange.clock` |
| `error.programada.acabada` | `error.scheduledChange.finished` |
| `error.programada.no_por_confirmar` | `error.scheduledChange.not_pending_confirmation` |
| `programada.hecha` | `scheduledChange.done` |
| `programada.no.protegido` | `scheduledChange.skipped.protected` |
| `programada.no.estado` | `scheduledChange.skipped.state` |
| `programada.no.cambio` | `scheduledChange.skipped.change` |
| `programada.no.plan` | `scheduledChange.skipped.plan` |
| `programada.no.ocupado` | `scheduledChange.skipped.busy` |
| `programada.no.usuario` | `scheduledChange.skipped.user` |
| `programada.no.pin` | `scheduledChange.skipped.pin` |
| `programada.no.apagado` | `scheduledChange.skipped.off` |
| `programada.no.reloj` | `scheduledChange.skipped.clock` |
| `programada.no.permiso` | `scheduledChange.skipped.permission` |
| `programada.no.aviso` | `scheduledChange.skipped.warning` |
| `programada.no.pin_cambio` | `scheduledChange.skipped.pin_change` |
| `programada.fallo.sin_contestar` | `scheduledChange.failed.no_answer` |
| `hallazgo.programada.que` | `finding.scheduledChange.what` |
| `hallazgo.programada.revisar` | `finding.scheduledChange.review` |
| `reporte.cobertura.en_curso` | `report.coverage.in_progress` |
| `reporte.cobertura.antes` | `report.coverage.before` |
| `reporte.cobertura.podado` | `report.coverage.pruned` |
| `reporte.cobertura.huecos` | `report.coverage.gaps` |
| `reporte.cobertura.nada` | `report.coverage.nothing` |
| `error.reporte.no_hay` | `error.report.none` |
| `tendencia.cambio` | `trend.change` |
| `tendencia.estable` | `trend.stable` |
| `tendencia.velocidad` | `trend.speed` |
| `tendencia.cable` | `trend.cable` |
| `tendencia.regla.tasa` | `trend.rule.rate` |
| `tendencia.regla.velocidad` | `trend.rule.speed` |
| `tendencia.regla.senal` | `trend.rule.signal` |
| `tendencia.regla.cable` | `trend.rule.cable` |
| `tendencia.puede.equipo` | `trend.maybe.device` |
| `tendencia.puede.velocidad` | `trend.maybe.speed` |
| `tendencia.puede.ap` | `trend.maybe.ap` |
| `tendencia.puede.canal` | `trend.maybe.channel` |
| `tendencia.puede.accion` | `trend.maybe.action` |
| `tendencia.sin_historia` | `trend.no_history` |
| `tendencia.sin_pruebas` | `trend.no_tests` |
| `tendencia.revisar.cable` | `trend.review.cable` |
| `tendencia.revisar.senal` | `trend.review.signal` |
| `error.bloqueo.no_configurado` | `error.block.not_configured` |
| `error.bloqueo.intocables` | `error.block.untouchables` |
| `error.bloqueo.intocable` | `error.block.untouchable` |
| `error.bloqueo.propio` | `error.block.self` |
| `error.bloqueo.de_la_red` | `error.block.network` |
| `error.bloqueo.mac` | `error.block.mac` |
| `error.bloqueo.no_visto` | `error.block.not_seen` |
| `error.bloqueo.nombre` | `error.block.name` |
| `error.bloqueo.motivo` | `error.block.reason` |
| `error.bloqueo.confirmar` | `error.block.confirm` |
| `error.bloqueo.confirmar_quitar` | `error.block.confirm_remove` |
| `error.bloqueo.ocupado` | `error.block.busy` |
| `error.bloqueo.ya` | `error.block.already` |
| `error.bloqueo.no_esta` | `error.block.absent` |
| `error.bloqueo.del_controlador` | `error.block.from_controller` |
| `error.bloqueo.no_reconoce` | `error.block.not_recognized` |
| `error.bloqueo.tope` | `error.block.limit` |
| `error.bloqueo.no_existe` | `error.block.not_found` |
| `error.controlador.no_contesta` | `error.controller.not_answering` |
| `error.controlador.huella` | `error.controller.fingerprint` |
| `error.controlador.llave` | `error.controller.key` |
| `error.controlador.rechaza` | `error.controller.rejects` |
| `error.controlador.ilegible` | `error.controller.unreadable` |
| `bloqueo.detalle.bloqueado` | `block.detail.blocked` |
| `bloqueo.detalle.sin_sacar` | `block.detail.not_dropped` |
| `bloqueo.detalle.libre` | `block.detail.free` |
| `bloqueo.detalle.no_quedo` | `block.detail.not_applied` |
| `bloqueo.detalle.sigue` | `block.detail.still_there` |
| `bloqueo.detalle.no_se_sabe` | `block.detail.unknown` |
| `bloqueo.aviso.reinicio` | `block.warning.restart` |
| `bloqueo.aviso.alcance` | `block.warning.scope` |
| `bloqueo.aviso.otros` | `block.warning.others` |
| `bloqueo.aviso.mac_rotatoria` | `block.warning.rotating_mac` |
| `bloqueo.aviso.no_llega` | `block.warning.unreachable` |
| `bloqueo.aviso.desde` | `block.warning.since` |
| `linea.bloqueo.bloquear` | `timeline.block.block` |
| `linea.bloqueo.desbloquear` | `timeline.block.unblock` |
| `linea.bloqueo.revisar` | `timeline.block.review` |
| `error.ficha.fecha` | `error.profile.date` |
| `error.ficha.garantia` | `error.profile.warranty` |
| `error.ficha.etiquetas` | `error.profile.labels` |
| `error.ficha.etiqueta` | `error.profile.label` |
| `error.ficha.documentos` | `error.profile.documents` |
| `error.ficha.documento` | `error.profile.document` |
| `error.ficha.enlace` | `error.profile.link` |
| `linea.version.so` | `timeline.version.os` |
| `linea.version.version` | `timeline.version.version` |
| `linea.version.serie` | `timeline.version.serial` |
| `linea.version.modelo` | `timeline.version.model` |
| `linea.motivo.version` | `timeline.reason.version` |
| `version.no_se_lee` | `version.unreadable` |
| `version.no_contesta` | `version.not_answering` |
| `version.no_lo_dice` | `version.not_stated` |
| `conector.nosabe.cisco_ios.0` | `connector.unknowns.cisco_ios.0` |
| `conector.nosabe.cisco_ios.1` | `connector.unknowns.cisco_ios.1` |
| `conector.nosabe.cisco_ewc.0` | `connector.unknowns.cisco_ewc.0` |
| `conector.nosabe.cisco_ewc.1` | `connector.unknowns.cisco_ewc.1` |
| `conector.nosabe.tapo.0` | `connector.unknowns.tapo.0` |
| `conector.nosabe.dahua.0` | `connector.unknowns.dahua.0` |
| `conector.nosabe.bambu.0` | `connector.unknowns.bambu.0` |
| `conector.nosabe.ipp.0` | `connector.unknowns.ipp.0` |
| `conector.nosabe.pc.0` | `connector.unknowns.pc.0` |
| `conector.nosabe.upnp.0` | `connector.unknowns.upnp.0` |
| `conector.nosabe.tplink.0` | `connector.unknowns.tplink.0` |
| `conector.nosabe.tplink.1` | `connector.unknowns.tplink.1` |
| `conector.nosabe.tplink.2` | `connector.unknowns.tplink.2` |
| `conector.nosabe.sondas.0` | `connector.unknowns.probes.0` |
| `conector.nosabe.internet.0` | `connector.unknowns.internet.0` |
| `conector.nosabe.velocidad.0` | `connector.unknowns.speed.0` |
| `conector.nosabe.syslog.0` | `connector.unknowns.syslog.0` |
| `error.switch.no_existe` | `error.switch.not_found` |
| `accion.motivo_no.sin_escritura` | `action.why_not.no_write_access` |
| `accion.motivo_no.sin_protegidos` | `action.why_not.no_protected_ports` |
| `accion.protegido.enlace_switch` | `action.protected.switch_link` |
| `error.switch.sin_escritura` | `error.switch.no_write_access` |
| `error.switch.solo_acciones` | `error.switch.actions_only` |
| `respaldo.equipo.otro_switch` | `backup.device.other_switch` |
| `accion.motivo_no.sin_cdp` | `action.why_not.no_cdp` |
| `error.ejecutor.sin_cdp` | `error.executor.no_cdp` |
| `conector.nosabe.onvif.0` | `connector.unknowns.onvif.0` |
| `conector.nosabe.onvif.1` | `connector.unknowns.onvif.1` |
| `conector.nosabe.rtsp.0` | `connector.unknowns.rtsp.0` |
| `camara.prueba.no_contesta` | `camera.test.not_answering` |
| `camara.prueba.credencial` | `camera.test.credential` |
| `camara.prueba.sin_perfiles` | `camera.test.no_profiles` |
| `camara.prueba.otra_direccion` | `camera.test.other_address` |
| `camara.prueba.sin_video` | `camera.test.no_video` |
| `camara.prueba.no_entiendo` | `camera.test.not_understood` |
| `camara.prueba.basic_sin_cifrar` | `camera.test.basic_unencrypted` |
| `error.camara.ip_fuera` | `error.camera.ip_outside` |
| `error.camara.descubrir_tope` | `error.camera.discover_limit` |
| `error.camara.no_disponible` | `error.camera.unavailable` |
| `error.equipo.flujo_generico` | `error.device.generic_stream` |
| `error.camara.probar_uno` | `error.camera.test_one` |
| `error.camara.descubrir_no` | `error.camera.discovery_unavailable` |
| `conector.nosabe.agente.0` | `connector.unknowns.agent.0` |
| `conector.nosabe.agente.1` | `connector.unknowns.agent.1` |
| `error.agente.ya` | `error.agent.already` |
| `error.agente.no_hay` | `error.agent.none` |
| `error.agente.tope` | `error.agent.limit` |
| `error.agente.broker` | `error.agent.broker` |
| `error.equipo.ruta_clave` | `error.device.path_with_secret` |
| `error.ficha.servicio` | `error.profile.service` |
| `error.ficha.servicios` | `error.profile.services` |
| `hallazgo.objeto.mqtt` | `finding.object.mqtt` |
| `hallazgo.mqtt.que` | `finding.mqtt.what` |
| `error.importar.formato` | `error.import.format` |
| `error.importar.grande` | `error.import.large` |
| `error.importar.demasiados` | `error.import.too_many` |
| `error.importar.mas_nueva` | `error.import.newer` |
| `error.importar.cambio` | `error.import.change` |
| `error.importar.conflicto` | `error.import.conflict` |
| `importar.conflicto.mac` | `import.conflict.mac` |
| `importar.conflicto.ip` | `import.conflict.ip` |
| `importar.conflicto.switch` | `import.conflict.switch` |
| `importar.aviso.convertido` | `import.warning.converted` |
| `importar.aviso.agente` | `import.warning.agent` |
| `importar.aviso.camara` | `import.warning.camera` |
| `importar.aviso.programadas` | `import.warning.scheduledChanges` |
| `importar.conflicto.ap` | `import.conflict.ap` |
| `importar.aviso.antes_grande` | `import.warning.previous_too_large` |
| `importar.conflicto.equipo` | `import.conflict.device` |
| `importar.aviso.por_confirmar` | `import.warning.to_confirm` |
| `error.exportar.grande` | `error.export.large` |
| `conector.nosabe.host.0` | `connector.unknowns.host.0` |
| `conector.nosabe.host.1` | `connector.unknowns.host.1` |
| `conector.nosabe.host.2` | `connector.unknowns.host.2` |
| `conector.nosabe.descubrimiento.0` | `connector.unknowns.discovery.0` |
| `conector.nosabe.descubrimiento.1` | `connector.unknowns.discovery.1` |
| `error.primer_arranque.codigo` | `error.first_run.code` |
| `error.primer_arranque.vencido` | `error.first_run.expired` |
| `error.primer_arranque.ficha` | `error.first_run.token` |
| `error.primer_arranque.hecho` | `error.first_run.done` |
| `error.primer_arranque.tope` | `error.first_run.limit` |
| `error.pin.formato` | `error.pin.format` |
| `error.pin.puesto` | `error.pin.already_set` |
| `error.sin_datos.ca` | `error.no_data.ca` |
| `lugar.red` | `location.network` |
| `error.switch.no_configurado` | `error.switch.not_configured` |
| `conector.campo.switch_host` | `connector.field.switch_host` |
| `conector.campo.switch_puerto` | `connector.field.switch_port` |
| `conector.campo.switches` | `connector.field.switches` |
| `conector.campo.ewc_url` | `connector.field.ewc_url` |
| `conector.campo.ewc_huella` | `connector.field.ewc_fingerprint` |
| `conector.campo.fuentescamaras` | `connector.field.camera_sources` |
| `conector.campo.bambu_servidor` | `connector.field.bambu_server` |
| `conector.campo.impresora_url` | `connector.field.printer_url` |
| `conector.campo.impresora_ip` | `connector.field.printer_ip` |
| `conector.campo.computadora_broker` | `connector.field.computer_broker` |
| `conector.campo.computadora_tema` | `connector.field.computer_topic` |
| `conector.campo.computadora_mac` | `connector.field.computer_mac` |
| `conector.campo.computadora_campos` | `connector.field.computer_fields` |
| `conector.campo.modem` | `connector.field.modem` |
| `conector.campo.upnp_descripcion` | `connector.field.upnp_description` |
| `conector.campo.tplink_url` | `connector.field.tplink_url` |
| `conector.campo.tplink_puerto` | `connector.field.tplink_port` |
| `conector.campo.sondas` | `connector.field.probes` |
| `conector.campo.internet` | `connector.field.internet` |
| `conector.campo.velocidad_url` | `connector.field.speed_url` |
| `conector.secreto.sw_usuario` | `connector.secret.sw_user` |
| `conector.secreto.sw_auth` | `connector.secret.sw_auth` |
| `conector.secreto.sw_priv` | `connector.secret.sw_priv` |
| `conector.secreto.ewc_usuario` | `connector.secret.ewc_user` |
| `conector.secreto.ewc_contrasena` | `connector.secret.ewc_password` |
| `conector.secreto.bambu_uid` | `connector.secret.bambu_uid` |
| `conector.secreto.bambu_serie` | `connector.secret.bambu_serial` |
| `conector.secreto.bambu_token` | `connector.secret.bambu_token` |
| `conector.secreto.mqtt_usuario` | `connector.secret.mqtt_user` |
| `conector.secreto.mqtt_contrasena` | `connector.secret.mqtt_password` |
| `conector.secreto.tplink_usuario` | `connector.secret.tplink_user` |
| `conector.secreto.tplink_contrasena` | `connector.secret.tplink_password` |
| `error.conector.no_existe` | `error.connector.not_found` |
| `error.conector.campo` | `error.connector.field` |
| `error.conector.de_mas` | `error.connector.too_many` |
| `error.conector.prueba_ocupada` | `error.connector.test_busy` |
| `error.conector.prueba_tiempo` | `error.connector.test_timeout` |
| `error.conector.otro_destino` | `error.connector.other_destination` |
| `error.plano.fondo_grande` | `error.floorPlan.background_too_large` |
| `error.plano.fondo_tipo` | `error.floorPlan.background_type` |
| `error.plano.fondo_ilegible` | `error.floorPlan.background_unreadable` |
| `error.plano.pisos` | `error.floorPlan.floors` |
| `error.plano.sin_fondo` | `error.floorPlan.no_background` |
| `error.plano.piso_no_existe` | `error.floorPlan.floor_not_found` |
| `error.plano.demasiados_pisos` | `error.floorPlan.too_many_floors` |

## API (`/api/v1`)

### api paths (130)

| Spanish | English |
|---|---|
| `/viva` | `/live` |
| `/sesion` | `/session` |
| `/primer-arranque` | `/first-run` |
| `/primer-arranque/reclamar` | `/first-run/claim` |
| `/primer-arranque/terminar` | `/first-run/finish` |
| `/sesion/pared` | `/session/wall` |
| `/sesion/preferencias` | `/session/preferences` |
| `/eventos` | `/events` |
| `/casa` | `/home` |
| `/casa/pisos` | `/home/floors` |
| `/casa/presencia` | `/home/presence` |
| `/casa/presencia/{equipo}` | `/home/presence/{device}` |
| `/casa/planos/{piso}` | `/home/floorPlans/{floor}` |
| `/red/diagramas/{diagrama}` | `/network/diagrams/{diagram}` |
| `/red/enlaces` | `/network/links` |
| `/red/enlaces/{enlace}` | `/network/links/{link}` |
| `/red/wifi/clientes` | `/network/wifi/clients` |
| `/red/wifi/clientes/{mac}` | `/network/wifi/clients/{mac}` |
| `/red/wifi/bloqueos` | `/network/wifi/blocks` |
| `/red/wifi/bloqueos/{mac}` | `/network/wifi/blocks/{mac}` |
| `/red/wifi/bloqueos/cambios/{cambio}` | `/network/wifi/blocks/changes/{change}` |
| `/red/wifi/aps` | `/network/wifi/aps` |
| `/red/wifi/vecinos` | `/network/wifi/neighbors` |
| `/red/wifi/mapa` | `/network/wifi/map` |
| `/red/wifi/sin-identificar` | `/network/wifi/unidentified` |
| `/red/switch` | `/network/switch` |
| `/red/switches` | `/network/switches` |
| `/red/switch/puertos/{puerto}` | `/network/switch/ports/{port}` |
| `/red/eventos` | `/network/events` |
| `/red/direcciones` | `/network/addresses` |
| `/red/observados` | `/network/observed` |
| `/red/buscar` | `/network/search` |
| `/equipos` | `/devices` |
| `/equipos/etiquetas` | `/devices/labels` |
| `/equipos/por-aprobar` | `/devices/pending` |
| `/equipos/por-aprobar/todos` | `/devices/pending/all` |
| `/equipos/reemplazo` | `/devices/replacement` |
| `/equipos/catalogos` | `/devices/catalogs` |
| `/equipos/guias` | `/devices/guides` |
| `/equipos/bambu` | `/devices/bambu` |
| `/equipos/bambu/portada` | `/devices/bambu/cover` |
| `/equipos/bambu/luz` | `/devices/bambu/light` |
| `/equipos/impresora` | `/devices/printer` |
| `/equipos/computadoras` | `/devices/computers` |
| `/equipos/router` | `/devices/router` |
| `/equipos/{equipo}` | `/devices/{device}` |
| `/equipos/{equipo}/retiro` | `/devices/{device}/retirement` |
| `/equipos/{equipo}/lugar` | `/devices/{device}/location` |
| `/equipos/{equipo}/secreto` | `/devices/{device}/secret` |
| `/equipos/{equipo}/agente` | `/devices/{device}/agent` |
| `/equipos/{equipo}/agente/rotar` | `/devices/{device}/agent/rotate` |
| `/equipos/{equipo}/versiones` | `/devices/{device}/versions` |
| `/equipos/{equipo}/expediente` | `/devices/{device}/record` |
| `/equipos/{equipo}/revisiones` | `/devices/{device}/revisions` |
| `/revisiones/{revision}/deshacer` | `/revisions/{revision}/undo` |
| `/camaras` | `/cameras` |
| `/camaras/descubiertas` | `/cameras/discovered` |
| `/camaras/descubrir` | `/cameras/discover` |
| `/camaras/probar` | `/cameras/test` |
| `/camaras/{camara}/flujo` | `/cameras/{camera}/stream` |
| `/operacion/salud` | `/operations/health` |
| `/operacion/incidentes` | `/operations/incidents` |
| `/operacion/foto` | `/operations/snapshot` |
| `/operacion/estadisticas` | `/operations/statistics` |
| `/operacion/metricas` | `/operations/metrics` |
| `/operacion/metricas/{clave}` | `/operations/metrics/{key}` |
| `/operacion/internet` | `/operations/internet` |
| `/operacion/proveedor` | `/operations/provider` |
| `/operacion/energia` | `/operations/power` |
| `/operacion/host` | `/operations/host` |
| `/operacion/syslog` | `/operations/syslog` |
| `/operacion/config-cambios` | `/operations/config-changes` |
| `/operacion/bitacora` | `/operations/auditLog` |
| `/operacion/bitacora/verificacion` | `/operations/auditLog/verification` |
| `/operacion/bitacora/exportar` | `/operations/auditLog/export` |
| `/respaldos` | `/backups` |
| `/respaldos/{equipo}` | `/backups/{device}` |
| `/respaldos/{equipo}/comparar` | `/backups/{device}/compare` |
| `/respaldos/{equipo}/puertos` | `/backups/{device}/ports` |
| `/respaldos/{equipo}/{respaldo}` | `/backups/{device}/{backup}` |
| `/respaldos/{equipo}/{respaldo}/archivo` | `/backups/{device}/{backup}/file` |
| `/acciones` | `/actions` |
| `/acciones/{accion}` | `/actions/{action}` |
| `/ajustes/usuarios` | `/settings/users` |
| `/ajustes/usuarios/{usuario}` | `/settings/users/{user}` |
| `/ajustes/sesiones` | `/settings/sessions` |
| `/ajustes/sesiones/{sesion}` | `/settings/sessions/{session}` |
| `/ajustes/paredes` | `/settings/walls` |
| `/ajustes/paredes/{llave}` | `/settings/walls/{key}` |
| `/ajustes/fuentes` | `/settings/sources` |
| `/ajustes/conectores` | `/settings/connectors` |
| `/conectores/tipos` | `/connectors/types` |
| `/conectores/bloques` | `/connectors/blocks` |
| `/conectores/{conector}/bloque` | `/connectors/{connector}/block` |
| `/conectores/{conector}/probar` | `/connectors/{connector}/test` |
| `/casa/pisos/{piso}` | `/home/floors/{floor}` |
| `/casa/pisos/importar` | `/home/floors/import` |
| `/casa/pisos/{piso}/fondo` | `/home/floors/{floor}/background` |
| `/ajustes/acerca` | `/settings/about` |
| `/red/expediente/{mac}` | `/network/record/{mac}` |
| `/casa/planos` | `/home/floorPlans` |
| `/red/switch/puertos/{puerto}/plantillas` | `/network/switch/ports/{port}/templates` |
| `/red/switch/puertos/{puerto}/simulacro` | `/network/switch/ports/{port}/dryRun` |
| `/red/switch/puertos/{puerto}/plan` | `/network/switch/ports/{port}/plan` |
| `/red/planes/{plan}` | `/network/plans/{plan}` |
| `/red/planes/{plan}/comprobar` | `/network/plans/{plan}/check` |
| `/red/planes/{plan}/prender` | `/network/plans/{plan}/on` |
| `/red/planes/{plan}/deshacer` | `/network/plans/{plan}/undo` |
| `/red/planes/{plan}/regresar` | `/network/plans/{plan}/revert` |
| `/red/planes/{plan}/dar-por-bueno` | `/network/plans/{plan}/accept` |
| `/operacion/auditoria` | `/operations/audit` |
| `/operacion/auditoria/{equipo}/{hallazgo}/silencio` | `/operations/audit/{device}/{finding}/silence` |
| `/operacion/linea-tiempo` | `/operations/timeline` |
| `/paneles` | `/panels` |
| `/paneles/orden` | `/panels/order` |
| `/paneles/{panel}` | `/panels/{panel}` |
| `/pared/panel` | `/wall/panel` |
| `/ajustes/paredes/{llave}/panel` | `/settings/walls/{key}/panel` |
| `/programadas` | `/scheduledChanges` |
| `/programadas/simular` | `/scheduledChanges/simulate` |
| `/programadas/{programada}/corridas` | `/scheduledChanges/{scheduledChange}/runs` |
| `/programadas/{programada}/confirmar` | `/scheduledChanges/{scheduledChange}/confirm` |
| `/programadas/{programada}` | `/scheduledChanges/{scheduledChange}` |
| `/operacion/reportes` | `/operations/reports` |
| `/operacion/reportes/{mes}` | `/operations/reports/{month}` |
| `/operacion/tendencias` | `/operations/trends` |
| `/casa/maqueta` | `/home/layout` |
| `/ajustes/exportar` | `/settings/export` |
| `/ajustes/importar/simulacro` | `/settings/import/dryRun` |
| `/ajustes/importar` | `/settings/import` |

### api path segments (108)

| Spanish | English |
|---|---|
| `viva` | `live` |
| `sesion` | `session` |
| `primer-arranque` | `first-run` |
| `reclamar` | `claim` |
| `terminar` | `finish` |
| `pared` | `wall` |
| `preferencias` | `preferences` |
| `eventos` | `events` |
| `casa` | `home` |
| `pisos` | `floors` |
| `presencia` | `presence` |
| `planos` | `floorPlans` |
| `red` | `network` |
| `diagramas` | `diagrams` |
| `enlaces` | `links` |
| `wifi` | `wifi` |
| `clientes` | `clients` |
| `bloqueos` | `blocks` |
| `cambios` | `changes` |
| `aps` | `aps` |
| `vecinos` | `neighbors` |
| `mapa` | `map` |
| `sin-identificar` | `unidentified` |
| `switch` | `switch` |
| `switches` | `switches` |
| `puertos` | `ports` |
| `direcciones` | `addresses` |
| `observados` | `observed` |
| `buscar` | `search` |
| `equipos` | `devices` |
| `etiquetas` | `labels` |
| `por-aprobar` | `pending` |
| `todos` | `all` |
| `reemplazo` | `replacement` |
| `catalogos` | `catalogs` |
| `guias` | `guides` |
| `bambu` | `bambu` |
| `portada` | `cover` |
| `luz` | `light` |
| `impresora` | `printer` |
| `computadoras` | `computers` |
| `router` | `router` |
| `retiro` | `retirement` |
| `lugar` | `location` |
| `secreto` | `secret` |
| `agente` | `agent` |
| `rotar` | `rotate` |
| `versiones` | `versions` |
| `expediente` | `record` |
| `revisiones` | `revisions` |
| `deshacer` | `undo` |
| `camaras` | `cameras` |
| `descubiertas` | `discovered` |
| `descubrir` | `discover` |
| `probar` | `test` |
| `flujo` | `stream` |
| `operacion` | `operations` |
| `salud` | `health` |
| `incidentes` | `incidents` |
| `foto` | `snapshot` |
| `estadisticas` | `statistics` |
| `metricas` | `metrics` |
| `internet` | `internet` |
| `proveedor` | `provider` |
| `energia` | `power` |
| `host` | `host` |
| `syslog` | `syslog` |
| `config-cambios` | `config-changes` |
| `bitacora` | `auditLog` |
| `verificacion` | `verification` |
| `exportar` | `export` |
| `respaldos` | `backups` |
| `comparar` | `compare` |
| `archivo` | `file` |
| `acciones` | `actions` |
| `ajustes` | `settings` |
| `usuarios` | `users` |
| `sesiones` | `sessions` |
| `paredes` | `walls` |
| `fuentes` | `sources` |
| `conectores` | `connectors` |
| `tipos` | `types` |
| `bloques` | `blocks` |
| `bloque` | `block` |
| `importar` | `import` |
| `fondo` | `background` |
| `acerca` | `about` |
| `plantillas` | `templates` |
| `simulacro` | `dryRun` |
| `plan` | `plan` |
| `planes` | `plans` |
| `comprobar` | `check` |
| `prender` | `enable` |
| `regresar` | `revert` |
| `dar-por-bueno` | `accept` |
| `auditoria` | `audit` |
| `silencio` | `silence` |
| `linea-tiempo` | `timeline` |
| `paneles` | `panels` |
| `orden` | `order` |
| `panel` | `panel` |
| `programadas` | `scheduledChanges` |
| `simular` | `simulate` |
| `corridas` | `runs` |
| `confirmar` | `confirm` |
| `reportes` | `reports` |
| `tendencias` | `trends` |
| `maqueta` | `layout` |

### api path parameters (21)

| Spanish | English |
|---|---|
| `equipo` | `device` |
| `piso` | `floor` |
| `diagrama` | `diagram` |
| `enlace` | `link` |
| `mac` | `mac` |
| `cambio` | `change` |
| `puerto` | `port` |
| `revision` | `revision` |
| `camara` | `camera` |
| `clave` | `key` |
| `respaldo` | `backup` |
| `accion` | `action` |
| `usuario` | `user` |
| `sesion` | `session` |
| `llave` | `key` |
| `conector` | `connector` |
| `plan` | `plan` |
| `hallazgo` | `finding` |
| `panel` | `panel` |
| `programada` | `scheduledChange` |
| `mes` | `month` |

### api query and path parameters (53)

| Spanish | English |
|---|---|
| `horas` | `hours` |
| `equipo` | `device` |
| `idioma` | `language` |
| `equipos` | `devices` |
| `piso` | `floor` |
| `diagrama` | `diagram` |
| `enlace` | `link` |
| `ap` | `ap` |
| `mac` | `mac` |
| `cambio` | `change` |
| `puerto` | `port` |
| `limite` | `limit` |
| `cursor` | `cursor` |
| `objeto` | `object` |
| `q` | `q` |
| `tipo` | `type` |
| `etapa` | `stage` |
| `etiqueta` | `label` |
| `viejo` | `old` |
| `confirmo` | `confirm` |
| `dias` | `days` |
| `revision` | `revision` |
| `camara` | `camera` |
| `cuando` | `when` |
| `clave` | `key` |
| `emisor` | `sender` |
| `severidad` | `severity` |
| `a` | `a` |
| `b` | `b` |
| `respaldo` | `backup` |
| `accion` | `action` |
| `usuario` | `user` |
| `sesion` | `session` |
| `llave` | `key` |
| `plantilla` | `template` |
| `descripcion` | `description` |
| `vlan` | `vlan` |
| `leer` | `read` |
| `plan` | `plan` |
| `hallazgo` | `finding` |
| `quien` | `who` |
| `desde` | `since` |
| `hasta` | `until` |
| `panel` | `panel` |
| `valor` | `value` |
| `fecha` | `date` |
| `hora` | `hour` |
| `programada` | `scheduledChange` |
| `mes` | `month` |
| `programadas` | `scheduledChanges` |
| `X-Pin` | `X-Pin` |
| `conector` | `connector` |
| `switch` | `switch` |

### operationIds (159)

| Spanish | English |
|---|---|
| `viva` | `live` |
| `entrar` | `login` |
| `quienSoy` | `whoAmI` |
| `salir` | `logout` |
| `primerArranque` | `firstRun` |
| `reclamarPrimerArranque` | `claimFirstRun` |
| `terminarPrimerArranque` | `finishFirstRun` |
| `entrarPared` | `wallLogin` |
| `preferenciasPropias` | `ownPreferences` |
| `eventosVivos` | `liveEvents` |
| `casaResumen` | `homeSummary` |
| `casaPisos` | `homeFloors` |
| `crearPiso` | `createFloor` |
| `presencia` | `presence` |
| `presenciaLinea` | `presenceTimeline` |
| `exportarPlano` | `exportFloorPlan` |
| `diagrama` | `diagram` |
| `guardarDiagrama` | `saveDiagram` |
| `crearEnlace` | `createLink` |
| `editarEnlace` | `editLink` |
| `borrarEnlace` | `deleteLink` |
| `clientesWifi` | `wifiClients` |
| `fichaWifi` | `wifiClientDetail` |
| `bloqueosWifi` | `wifiBlocks` |
| `cambiarBloqueoWifi` | `changeWifiBlock` |
| `puedeBloquear` | `canBlock` |
| `cambioBloqueoWifi` | `wifiBlockChange` |
| `aps` | `aps` |
| `vecinos` | `neighbors` |
| `mapaDistancia` | `distanceMap` |
| `sinIdentificar` | `unidentified` |
| `switch` | `switch` |
| `switches` | `switches` |
| `puerto` | `port` |
| `eventosRed` | `networkEvents` |
| `direcciones` | `addresses` |
| `observados` | `observed` |
| `buscar` | `search` |
| `listarEquipos` | `listDevices` |
| `crearEquipo` | `createDevice` |
| `etiquetas` | `labels` |
| `porAprobar` | `listPending` |
| `aprobar` | `approve` |
| `aprobarTodos` | `approveAll` |
| `planReemplazo` | `replacementPlan` |
| `reemplazar` | `replace` |
| `catalogos` | `catalogs` |
| `guias` | `guides` |
| `bambu` | `bambu` |
| `portadaBambu` | `bambuCover` |
| `luzBambu` | `bambuLight` |
| `impresora` | `printer` |
| `computadoras` | `computers` |
| `routerTplink` | `routerTplink` |
| `equipo` | `device` |
| `editarEquipo` | `editDevice` |
| `borrarEquipo` | `deleteDevice` |
| `retirarEquipo` | `retireDevice` |
| `reactivarEquipo` | `reactivateDevice` |
| `moverEquipo` | `moveDevice` |
| `quitarLugar` | `removeLocation` |
| `ponerSecreto` | `setSecret` |
| `agente` | `agent` |
| `crearAgente` | `createAgent` |
| `revocarAgente` | `revokeAgent` |
| `rotarAgente` | `rotateAgent` |
| `versiones` | `versions` |
| `expediente` | `record` |
| `revisiones` | `revisions` |
| `deshacer` | `undo` |
| `listarCamaras` | `listCameras` |
| `camarasDescubiertas` | `discoveredCameras` |
| `descubrirCamaras` | `discoverCameras` |
| `probarCamara` | `testCamera` |
| `flujoCamara` | `cameraStream` |
| `salud` | `health` |
| `incidentes` | `incidents` |
| `foto` | `snapshot` |
| `estadisticas` | `statistics` |
| `clavesMetricas` | `metricKeys` |
| `metrica` | `metric` |
| `internet` | `internet` |
| `proveedor` | `provider` |
| `energia` | `power` |
| `saludHost` | `hostHealth` |
| `syslog` | `syslog` |
| `configCambios` | `configChanges` |
| `bitacora` | `auditLog` |
| `verificarBitacora` | `verifyAuditLog` |
| `exportarBitacora` | `exportAuditLog` |
| `listarRespaldos` | `listBackups` |
| `tomarRespaldo` | `takeBackup` |
| `subirRespaldo` | `uploadBackup` |
| `compararRespaldos` | `compareBackups` |
| `compararPuertos` | `comparePorts` |
| `verRespaldo` | `viewBackup` |
| `borrarRespaldo` | `deleteBackup` |
| `descargarRespaldo` | `downloadBackup` |
| `accionesDisponibles` | `availableActions` |
| `ejecutarAccion` | `runAction` |
| `accionEstado` | `actionState` |
| `listarUsuarios` | `listUsers` |
| `crearUsuario` | `createUser` |
| `editarUsuario` | `editUser` |
| `borrarUsuario` | `deleteUser` |
| `listarSesiones` | `listSessions` |
| `cerrarSesion` | `closeSession` |
| `listarLlavesPared` | `listWallKeys` |
| `crearLlavePared` | `createWallKey` |
| `revocarLlavePared` | `revokeWallKey` |
| `fuentes` | `sources` |
| `conectores` | `connectors` |
| `tiposConector` | `connectorTypes` |
| `bloquesConector` | `connectorBlocks` |
| `ponerBloqueConector` | `setConnectorBlock` |
| `quitarBloqueConector` | `removeConnectorBlock` |
| `probarConector` | `testConnector` |
| `editarPiso` | `editFloor` |
| `quitarPiso` | `removeFloor` |
| `importarPisos` | `importFloors` |
| `fondoPiso` | `floorBackground` |
| `ponerFondoPiso` | `setFloorBackground` |
| `quitarFondoPiso` | `removeFloorBackground` |
| `acerca` | `about` |
| `expedienteMac` | `macRecord` |
| `exportarPlanos` | `exportFloorPlans` |
| `plantillasPuerto` | `portTemplates` |
| `simulacro` | `dryRun` |
| `aplicarPlan` | `applyPlan` |
| `planEstado` | `planState` |
| `comprobarPlan` | `checkPlan` |
| `prenderPlan` | `enablePlanPort` |
| `deshacerPlan` | `undoPlan` |
| `regresarPlan` | `revertPlan` |
| `darPorBueno` | `acceptPlan` |
| `auditoria` | `audit` |
| `silenciarHallazgo` | `silenceFinding` |
| `oirHallazgo` | `unsilenceFinding` |
| `lineaTiempo` | `timeline` |
| `paneles` | `panels` |
| `crearPanel` | `createPanel` |
| `ordenarPaneles` | `sortPanels` |
| `guardarPanel` | `savePanel` |
| `borrarPanel` | `deletePanel` |
| `panelPared` | `wallPanel` |
| `ponerPanelPared` | `setWallPanel` |
| `programadas` | `scheduledChanges` |
| `programar` | `scheduleChange` |
| `simularProgramada` | `simulateScheduledChange` |
| `corridasProgramada` | `scheduledChangeRuns` |
| `confirmarProgramada` | `confirmScheduledChange` |
| `cancelarProgramada` | `cancelScheduledChange` |
| `reportes` | `reports` |
| `reporte` | `report` |
| `tendencias` | `trends` |
| `maqueta` | `layout` |
| `exportar` | `export` |
| `simularImportacion` | `simulateImport` |
| `importar` | `import` |

### api tags (14)

| Spanish | English |
|---|---|
| `viva` | `live` |
| `sesion` | `session` |
| `primer-arranque` | `first-run` |
| `eventos` | `events` |
| `casa` | `home` |
| `red` | `network` |
| `equipos` | `devices` |
| `revisiones` | `revisions` |
| `camaras` | `cameras` |
| `operacion` | `operations` |
| `respaldos` | `backups` |
| `acciones` | `actions` |
| `ajustes` | `settings` |
| `conectores` | `connectors` |

### api schema names (154)

| Spanish | English |
|---|---|
| `Error` | `Error` |
| `PrimerArranque` | `FirstRun` |
| `TerminarPrimerArranque` | `FinishFirstRun` |
| `Observado` | `Observed` |
| `Rol` | `Role` |
| `Preferencias` | `Preferences` |
| `Sesion` | `Session` |
| `Interfaz` | `Interface` |
| `Lugar` | `Location` |
| `Vigilancia` | `Monitoring` |
| `RolRed` | `NetworkRole` |
| `Flujo` | `Stream` |
| `EquipoNuevo` | `NewDevice` |
| `Equipo` | `Device` |
| `Documento` | `Document` |
| `SoftwareLeido` | `SoftwareReading` |
| `FuenteVersion` | `VersionSource` |
| `EscritoPor` | `WrittenBy` |
| `Versiones` | `Versions` |
| `CambioVersion` | `VersionChange` |
| `PorAprobar` | `Pending` |
| `Plan` | `Plan` |
| `Enlace` | `Link` |
| `EnlaceNuevo` | `NewLink` |
| `Nodo` | `Node` |
| `Grupo` | `Group` |
| `Diagrama` | `Diagram` |
| `DiagramaCambios` | `DiagramChanges` |
| `Revision` | `Revision` |
| `Expediente` | `Record` |
| `Piso` | `Floor` |
| `Presencia` | `Presence` |
| `Incidente` | `Incident` |
| `Hallazgo` | `Finding` |
| `Punto` | `Point` |
| `Serie` | `Series` |
| `ClienteWifi` | `WifiClient` |
| `ProtocoloWifi` | `WifiProtocol` |
| `CalidadWifi` | `WifiQuality` |
| `FichaWifi` | `WifiClientDetail` |
| `EstadoWifi` | `WifiState` |
| `ClienteTplink` | `TplinkClient` |
| `HistoriaWifi` | `WifiHistory` |
| `BloqueoWifiNuevo` | `NewWifiBlock` |
| `BloqueoWifi` | `WifiBlock` |
| `IntocableWifi` | `UntouchableWifiClient` |
| `PuedeBloquear` | `CanBlock` |
| `BloqueosWifi` | `WifiBlocks` |
| `CambioBloqueoWifi` | `WifiBlockChange` |
| `Ap` | `Ap` |
| `Vecino` | `Neighbor` |
| `Puerto` | `Port` |
| `SwitchResumen` | `SwitchSummary` |
| `Switch` | `Switch` |
| `EventoRed` | `NetworkEvent` |
| `Anillo` | `Ring` |
| `Direccion` | `Address` |
| `Hallado` | `SearchMatch` |
| `CamarasDescubiertas` | `DiscoveredCameras` |
| `CamaraDescubierta` | `DiscoveredCamera` |
| `PruebaCamara` | `CameraTest` |
| `ResultadoPrueba` | `TestResult` |
| `Camara` | `Camera` |
| `FlujoVideo` | `VideoStream` |
| `Bambu` | `Bambu` |
| `Impresora` | `Printer` |
| `Agente` | `Agent` |
| `EstadoBroker` | `BrokerState` |
| `AgenteBaja` | `RevokedAgent` |
| `AgenteNuevo` | `NewAgent` |
| `Computadora` | `Computer` |
| `RouterAp` | `RouterAp` |
| `SaludHost` | `HostHealth` |
| `Internet` | `Internet` |
| `ProveedorPeriodo` | `ProviderPeriod` |
| `Proveedor` | `Provider` |
| `Energia` | `Power` |
| `Hueco` | `Gap` |
| `EstadisticaDia` | `DailyStatistic` |
| `Foto` | `Snapshot` |
| `Syslog` | `Syslog` |
| `CambioConfig` | `ConfigChange` |
| `Asiento` | `AuditEntry` |
| `VerificacionBitacora` | `AuditLogVerification` |
| `Respaldo` | `Backup` |
| `RespaldosEquipo` | `DeviceConfigBackups` |
| `FilaDif` | `DiffRow` |
| `Comparacion` | `Comparison` |
| `Accion` | `Action` |
| `AccionEstado` | `ActionState` |
| `AccionDisponible` | `AvailableAction` |
| `Usuario` | `User` |
| `UsuarioNuevo` | `NewUser` |
| `SesionAbierta` | `OpenSession` |
| `LlavePared` | `WallKey` |
| `Fuente` | `Source` |
| `Conector` | `Connector` |
| `Rearme` | `Reload` |
| `TipoConector` | `ConnectorType` |
| `CampoConector` | `ConnectorField` |
| `BloqueNuevo` | `NewConnectorBlock` |
| `BloqueConector` | `ConnectorBlock` |
| `PruebaConector` | `ConnectorTest` |
| `PisoNuevo` | `NewFloor` |
| `FondoPiso` | `FloorBackground` |
| `Acerca` | `About` |
| `Catalogos` | `Catalogs` |
| `Guia` | `Guide` |
| `Resumen` | `Summary` |
| `InterfazNueva` | `NewInterface` |
| `ExpedienteMac` | `MacRecord` |
| `Texto` | `Text` |
| `Textos` | `Texts` |
| `Tarea` | `Task` |
| `PlantillaPuerto` | `PortTemplate` |
| `RenglonSimulacro` | `DryRunLine` |
| `Simulacro` | `DryRun` |
| `RenglonPlan` | `PlanLine` |
| `PlanEstado` | `PlanState` |
| `HallazgoAuditoria` | `AuditFinding` |
| `Auditoria` | `Audit` |
| `CambioLinea` | `TimelineChange` |
| `NombreAccion` | `ActionName` |
| `Pieza` | `Piece` |
| `Escena` | `Scene` |
| `PanelNuevo` | `NewPanel` |
| `PanelGuardado` | `SavedPanel` |
| `Panel` | `Panel` |
| `Paneles` | `Panels` |
| `Cuando` | `When` |
| `ProgramadaNueva` | `NewScheduledChange` |
| `Programada` | `ScheduledChange` |
| `CorridaProgramada` | `ScheduledChangeRun` |
| `Cobertura` | `Coverage` |
| `Reporte` | `Report` |
| `Medida` | `Measure` |
| `Tendencia` | `Trend` |
| `SinHistoria` | `NoHistory` |
| `Maqueta` | `Layout` |
| `PisoMaqueta` | `LayoutFloor` |
| `CuartoMaqueta` | `LayoutRoom` |
| `VersionDisponible` | `AvailableVersion` |
| `Exportacion` | `Export` |
| `SilencioExportado` | `ExportedSilence` |
| `PisoExportado` | `ExportedFloor` |
| `CuartoExportado` | `ExportedRoom` |
| `PuntosExportados` | `ExportedPoints` |
| `ArchivoImportado` | `ImportedFile` |
| `ImportacionAplicar` | `ImportApply` |
| `SimulacroImportacion` | `ImportDryRun` |
| `CambioImportado` | `ImportedChange` |
| `ProgramadaImportada` | `ImportedScheduledChange` |
| `AvisoImportacion` | `ImportWarning` |
| `ImportacionHecha` | `ImportResult` |

### api JSON fields (527)

`fondo`: `background` on a floor, `depth` on a room (`fondoCm` → `depthCm`).

| Spanish | English |
|---|---|
| `codigo` | `code` |
| `mensaje` | `message` |
| `detalle` | `detail` |
| `idPeticion` | `requestId` |
| `textos` | `texts` |
| `pendiente` | `pending` |
| `huellaCA` | `caFingerprint` |
| `ficha` | `token` |
| `idioma` | `language` |
| `admin` | `admin` |
| `usuario` | `user` |
| `contrasena` | `password` |
| `pin` | `pin` |
| `velocidad` | `speed` |
| `proveedor` | `provider` |
| `casa` | `home` |
| `ip` | `ip` |
| `mac` | `mac` |
| `fabricante` | `vendor` |
| `nombreSugerido` | `suggestedName` |
| `vistoUltimo` | `lastSeen` |
| `conectado` | `connected` |
| `enInventario` | `inInventory` |
| `tema` | `theme` (the screen's: preferences, scene) / `topic` (an agent's MQTT topic) |
| `nivel` | `level` |
| `reducirMovimiento` | `reduceMotion` |
| `rol` | `role` |
| `expira` | `expires` |
| `preferencias` | `preferences` |
| `id` | `id` |
| `macPrivada` | `privateMac` |
| `modoIp` | `ipMode` |
| `ipEsperada` | `expectedIp` |
| `vista` | `view` |
| `donde` | `where` |
| `piso` | `floor` |
| `x` | `x` |
| `y` | `y` |
| `angulo` | `angle` |
| `etiqueta` | `label` |
| `tipo` | `type` |
| `puerto` | `port` |
| `calidad` | `quality` |
| `seApagaAProposito` | `offOnPurpose` |
| `emisorSyslog` | `syslogSender` |
| `presencia` | `presence` |
| `puntoFijo` | `fixedPoint` |
| `ap` | `ap` |
| `regla` | `rule` |
| `ruta` | `path` |
| `perfil` | `profile` |
| `canal` | `channel` |
| `secreto` | `secret` |
| `serviciosVigilados` | `watchedServices` |
| `nombre` | `name` |
| `icono` | `icon` |
| `modelo` | `model` |
| `dueno` | `owner` |
| `notas` | `notes` |
| `macs` | `macs` |
| `lugar` | `location` |
| `vigilancia` | `monitoring` |
| `rolRed` | `networkRole` |
| `flujos` | `streams` |
| `interfaces` | `interfaces` |
| `serie` | `serial` |
| `softwareSO` | `softwareOs` |
| `softwareVersion` | `softwareVersion` |
| `compra` | `purchase` |
| `garantia` | `warranty` |
| `etiquetas` | `labels` |
| `documentos` | `documents` |
| `etapa` | `stage` |
| `estado` | `state` |
| `estadoDesde` | `stateSince` |
| `reemplazaA` | `replaces` |
| `revision` | `revision` |
| `garantiaDias` | `warrantyDays` |
| `softwareLeido` | `softwareReading` |
| `titulo` | `title` |
| `valor` | `value` |
| `so` | `os` |
| `version` | `version` |
| `fuente` | `source` |
| `primera` | `first` |
| `ultima` | `last` |
| `quien` | `who` |
| `cuando` | `when` |
| `leidoNo` | `unreadReason` |
| `escrito` | `written` |
| `datos` | `data` |
| `siguiente` | `next` |
| `equipo` | `device` |
| `campo` | `field` |
| `antes` | `before` |
| `despues` | `after` |
| `hasta` | `until` |
| `macCambiadaDe` | `macChangedFrom` |
| `hereda` | `inherits` |
| `pasos` | `steps` |
| `a` | `a` (a link's end, next to `b`) / `to` (next to `from`) |
| `b` | `b` |
| `origen` | `origin` |
| `mbps` | `mbps` |
| `grupo` | `group` |
| `color` | `color` |
| `ancho` | `width` |
| `alto` | `height` |
| `automatico` | `automatic` |
| `equipos` | `devices` |
| `nodos` | `nodes` |
| `grupos` | `groups` |
| `enlaces` | `links` |
| `objeto` | `object` |
| `objetoId` | `objectId` |
| `resumen` | `summary` |
| `deshecha` | `undone` |
| `dias` | `days` |
| `minutos` | `minutes` |
| `porAp` | `byAp` |
| `porBanda` | `byBand` |
| `ssids` | `ssids` |
| `senal` | `signal` |
| `min` | `min` |
| `prom` | `avg` |
| `max` | `max` |
| `porHora` | `perHour` |
| `saltos` | `hops` |
| `salidas` | `exits` |
| `ips` | `ips` |
| `puertos` | `ports` |
| `alturaCm` | `heightCm` |
| `muros` | `wallSegments` |
| `anchoCm` | `widthCm` |
| `fondoCm` | `depthCm` |
| `fondo` | `background` |
| `cuartos` | `rooms` |
| `puntos` | `points` |
| `enCasa` | `atHome` |
| `inicio` | `start` |
| `fin` | `end` |
| `causa` | `cause` |
| `porque` | `why` |
| `linea` | `line` |
| `texto` | `text` |
| `que` | `what` |
| `revisar` | `review` |
| `t` | `t` |
| `v` | `v` |
| `clave` | `key` |
| `unidad` | `unit` |
| `ssid` | `ssid` |
| `banda` | `band` |
| `rssi` | `rssi` |
| `snr` | `snr` |
| `desde` | `since` |
| `via` | `via` |
| `protocolo` | `protocol` |
| `vlan` | `vlan` |
| `autenticacion` | `authentication` |
| `bloqueable` | `blockable` |
| `porRssi` | `byRssi` |
| `porSnr` | `bySnr` |
| `conexion` | `connection` |
| `ahora` | `now` |
| `tplink` | `tplink` |
| `historia` | `history` |
| `conectadoDesde` | `connectedSince` |
| `cableado` | `wired` |
| `invitado` | `guest` |
| `nota` | `note` |
| `bajadaBps` | `downloadBps` |
| `subidaBps` | `uploadBps` |
| `leido` | `read` |
| `cambiosAp` | `apChanges` |
| `de` | `from` |
| `desconexiones` | `disconnections` |
| `huecos` | `gaps` |
| `accion` | `action` |
| `motivo` | `reason` |
| `confirmado` | `confirmed` |
| `marca` | `brand` |
| `puede` | `can` |
| `motivoNo` | `whyNot` |
| `entraPor` | `entersVia` |
| `por` | `via` |
| `bloqueado` | `blocked` |
| `avisos` | `notices` |
| `faltan` | `missing` |
| `bloqueados` | `blocked` |
| `intocables` | `untouchables` |
| `maximo` | `max` |
| `quedan` | `remain` |
| `libre` | `free` |
| `enCurso` | `inProgress` |
| `ultimo` | `last` |
| `fase` | `phase` |
| `paso` | `step` |
| `quedo` | `outcome` |
| `sesion` | `session` |
| `duraS` | `durationS` |
| `clientes` | `clients` |
| `senalPromedio` | `averageSignal` |
| `radios` | `radios` |
| `anchoMhz` | `widthMhz` |
| `encendido` | `on` |
| `usoCanal` | `channelUtilization` |
| `estaciones` | `stations` |
| `motivoApagado` | `offReason` |
| `propio` | `own` |
| `descripcion` | `description` |
| `duplex` | `duplex` |
| `troncal` | `trunk` |
| `entradaBps` | `inBps` |
| `salidaBps` | `outBps` |
| `errores` | `errors` |
| `descartes` | `discards` |
| `poe` | `poe` |
| `clase` | `class` |
| `watts` | `watts` |
| `vecino` | `neighbor` |
| `plataforma` | `platform` |
| `cambioHaceS` | `changedAgoS` |
| `protegido` | `protected` |
| `bloquea` | `blocks` |
| `aviso` | `warning` |
| `lento` | `slow` |
| `principal` | `main` |
| `escribe` | `writes` |
| `temperatura` | `temperature` |
| `cpu` | `cpu` |
| `poeUsadoW` | `poeUsedW` |
| `poePresupuestoW` | `poeBudgetW` |
| `encendidoS` | `uptimeS` |
| `stpCambios` | `stpChanges` |
| `sinGuardar` | `unsaved` |
| `vlans` | `vlans` |
| `error` | `error` |
| `switch` | `switch` |
| `dCm` | `dCm` |
| `dMinCm` | `dMinCm` |
| `dMaxCm` | `dMaxCm` |
| `realCm` | `realCm` |
| `modo` | `mode` |
| `diferencia` | `difference` |
| `hardware` | `hardware` |
| `visto` | `seen` |
| `ok` | `ok` |
| `perfiles` | `profiles` |
| `token` | `token` |
| `codec` | `codec` |
| `elegido` | `chosen` |
| `basica` | `basic` |
| `ultimaImagen` | `lastImage` |
| `webrtc` | `webrtc` |
| `mse` | `mse` |
| `enLinea` | `online` |
| `avance` | `progress` |
| `capa` | `layer` |
| `capas` | `layers` |
| `restanteS` | `remainingS` |
| `termina` | `ends` |
| `tarea` | `task` |
| `portada` | `cover` |
| `camara` | `camera` |
| `boquilla` | `nozzle` |
| `actual` | `current` |
| `objetivo` | `target` |
| `cama` | `bed` |
| `luz` | `light` |
| `ams` | `ams` |
| `bandeja` | `tray` |
| `material` | `material` |
| `activa` | `active` |
| `humedadAms` | `amsHumidity` |
| `tintas` | `inks` |
| `porcentaje` | `percentage` |
| `creado` | `created` |
| `rotado` | `rotated` |
| `descartados` | `dropped` |
| `broker` | `broker` |
| `revocado` | `revoked` |
| `servicios` | `services` |
| `activo` | `active` |
| `parches` | `patches` |
| `parchesRevisado` | `patchesCheckedAt` |
| `ram` | `ram` |
| `disco` | `disk` |
| `encendidoH` | `uptimeH` |
| `ssh` | `ssh` |
| `discos` | `disks` |
| `pct` | `pct` |
| `esRaspberry` | `isRaspberryPi` |
| `bajoVoltajeAhora` | `undervoltageNow` |
| `bajoVoltajeDesdeArranque` | `undervoltageSinceBoot` |
| `frenadaAhora` | `throttledNow` |
| `frenadaDesdeArranque` | `throttledSinceBoot` |
| `discoPct` | `diskPct` |
| `ramPct` | `ramPct` |
| `carga` | `load` |
| `discoLibreGb` | `diskFreeGb` |
| `modem` | `modem` |
| `latenciaMs` | `latencyMs` |
| `perdidaPct` | `lossPct` |
| `bajadaMbps` | `downloadMbps` |
| `subidaMbps` | `uploadMbps` |
| `velocidadMedida` | `measuredSpeed` |
| `consumoBajadaBps` | `downloadUsageBps` |
| `consumoSubidaBps` | `uploadUsageBps` |
| `caidas7d` | `outages7d` |
| `caidas30d` | `outages30d` |
| `ultimaCaida` | `lastOutage` |
| `caidoMin7d` | `downMinutes7d` |
| `periodo` | `period` |
| `sinInternet` | `noInternet` |
| `porProveedor` | `byProvider` |
| `disponibilidad` | `availability` |
| `meses` | `months` |
| `kwhMes` | `kwhPerMonth` |
| `horas` | `hours` |
| `fecha` | `date` |
| `maxClientes` | `maxClients` |
| `horaMax` | `peakHour` |
| `nuevos` | `new` |
| `caidasPuertos` | `portOutages` |
| `topPuertos` | `topPorts` |
| `bytes` | `bytes` |
| `presenciaMin` | `presenceMinutes` |
| `cuandoWifi` | `wifiSince` |
| `anillos` | `rings` |
| `emisor` | `sender` |
| `severidad` | `severity` |
| `n` | `n` |
| `hash` | `hash` |
| `integra` | `intact` |
| `renglones` | `lines` |
| `primeraFalla` | `firstFailure` |
| `verificada` | `verified` |
| `tomado` | `taken` |
| `arranque` | `start` |
| `respaldos` | `backups` |
| `enVivo` | `live` |
| `enVivoNo` | `liveUnavailable` |
| `na` | `na` |
| `nb` | `nb` |
| `cuenta` | `account` |
| `cambia` | `changes` |
| `quita` | `removes` |
| `agrega` | `adds` |
| `filas` | `rows` |
| `programada` | `scheduledChange` |
| `acciones` | `actions` |
| `limitadas` | `limited` |
| `noAplica` | `notApplicable` |
| `programables` | `schedulable` |
| `noProgramable` | `notSchedulable` |
| `ultimaEntrada` | `lastLogin` |
| `aparato` | `device` |
| `creada` | `created` |
| `panel` | `panel` |
| `ultimaBuena` | `lastGood` |
| `cadaS` | `intervalS` |
| `falta` | `missing` |
| `mayorKb` | `largestKb` |
| `mayorKbDesde` | `largestKbSince` |
| `fuentes` | `sources` |
| `descubre` | `discovers` |
| `reconoce` | `recognizes` |
| `como` | `how` |
| `tope` | `limit` |
| `lecturaKb` | `readingKb` |
| `minimoS` | `minIntervalS` |
| `noSabe` | `unknowns` |
| `rearme` | `reload` |
| `cambiado` | `changed` |
| `armado` | `armed` |
| `deFabrica` | `factoryDefault` |
| `saleAInternet` | `reachesInternet` |
| `campos` | `fields` |
| `secretos` | `secrets` |
| `opcional` | `optional` |
| `duracionMs` | `durationMs` |
| `conteo` | `count` |
| `orden` | `order` |
| `commit` | `commit` |
| `contrato` | `contract` |
| `memoriaMb` | `memoryMb` |
| `cpuPct` | `cpuPct` |
| `disponible` | `available` |
| `tipos` | `types` |
| `iconos` | `icons` |
| `internet` | `internet` |
| `problemas` | `problems` |
| `porRevisar` | `toReview` |
| `desconocidosHoy` | `unknownToday` |
| `trafico` | `traffic` |
| `enlace` | `link` |
| `tareas` | `tasks` |
| `plan` | `plan` |
| `hoy` | `today` |
| `patron` | `pattern` |
| `opciones` | `options` |
| `hace` | `ago` |
| `comando` | `command` |
| `plantilla` | `template` |
| `huella` | `fingerprint` |
| `respaldo` | `backup` |
| `copiar` | `copy` |
| `inverso` | `reverse` |
| `corta` | `cuts` |
| `esperaS` | `waitS` |
| `resultado` | `result` |
| `renglon` | `line` |
| `noPuede` | `cannot` |
| `cerrado` | `closed` |
| `gravedad` | `severity` |
| `bloque` | `block` |
| `lineas` | `lines` |
| `silenciado` | `silenced` |
| `calificacion` | `rating` |
| `revisadas` | `reviewed` |
| `total` | `total` |
| `cumplen` | `pass` |
| `hallazgos` | `findings` |
| `noSeSabe` | `unknown` |
| `equipoId` | `deviceId` |
| `carril` | `lane` |
| `origenes` | `origins` |
| `ref` | `ref` |
| `candidatos` | `candidates` |
| `quedoIgual` | `unchanged` |
| `sinComprobar` | `unchecked` |
| `bloques` | `blocks` |
| `respaldoA` | `backupA` |
| `respaldoB` | `backupB` |
| `enlazados` | `linked` |
| `camaras` | `cameras` |
| `metrica` | `metric` |
| `personas` | `people` |
| `piezas` | `pieces` |
| `escena` | `scene` |
| `paneles` | `panels` |
| `abre` | `opens` |
| `hora` | `hour` |
| `zona` | `timezone` |
| `porConfirmar` | `toConfirm` |
| `cancelada` | `cancelled` |
| `tocaba` | `due` |
| `mes` | `month` |
| `completo` | `complete` |
| `bajadaGb` | `downloadGb` |
| `subidaGb` | `uploadGb` |
| `kwh` | `kwh` |
| `cobertura` | `coverage` |
| `caidas` | `outages` |
| `lista` | `list` |
| `consumo` | `usage` |
| `gb` | `gb` |
| `coberturaPuertos` | `portCoverage` |
| `energia` | `power` |
| `cambios` | `changes` |
| `hechas` | `done` |
| `fallidas` | `failed` |
| `planes` | `plans` |
| `programadas` | `scheduledChanges` |
| `noHechas` | `notDone` |
| `inventario` | `inventory` |
| `configuracion` | `configuration` |
| `salud` | `health` |
| `incidentes` | `incidents` |
| `muestras` | `samples` |
| `veredicto` | `verdict` |
| `confianza` | `trust` |
| `puedeSer` | `possible` |
| `terreno` | `lot` |
| `pisos` | `floors` |
| `escalera` | `stairs` |
| `poligono` | `polygon` |
| `entrada` | `entrance` |
| `abierto` | `open` |
| `estilo` | `style` |
| `acostado` | `lying` |
| `preparada` | `prepared` |
| `nueva` | `new` |
| `formato` | `format` |
| `tonatiuh` | `tonatiuh` |
| `exportado` | `exported` |
| `red` | `network` |
| `prefijo` | `prefix` |
| `dhcpDesde` | `dhcpStart` |
| `diagrama` | `diagram` |
| `silencios` | `silences` |
| `hallazgo` | `finding` |
| `dibujo` | `drawing` |
| `escaleraNombre` | `stairsName` |
| `vertical` | `vertical` |
| `archivo` | `file` |
| `convertido` | `converted` |
| `conflictos` | `conflicts` |
| `conProgramadas` | `withScheduledChanges` |
| `entra` | `enters` |
| `agregados` | `added` |
| `cambiados` | `changed` |
| `quitados` | `removed` |
| `vence` | `expires` |
| `llave` | `key` |
| `vecinos` | `neighbors` |
| `canales` | `channels` |
| `redes` | `networks` |
| `masFuerte` | `strongest` |
| `sugerencias` | `suggestions` |
| `sugerido` | `suggested` |
| `aps` | `aps` |
| `p0` | `p0` |
| `direcciones` | `addresses` |
| `aprobados` | `approved` |
| `viejo` | `old` |
| `encendida` | `on` |
| `nuevo` | `new` |
| `base64` | `base64` |
| `plantillas` | `templates` |
| `deTodosModos` | `anyway` |
| `comparableDesde` | `comparableSince` |
| `quienes` | `who` |
| `siguientes` | `next` |
| `sinHistoria` | `noHistory` |
| `calculado` | `computed` |

### api enum values (275)

Area-specific meanings: severity `alta/media/baja` → `high/medium/low`; printer `lista` → `ready`; field type `lista` → `list`; schedule `una` → `once`.

| Spanish | English |
|---|---|
| `es` | `es` |
| `en` | `en` |
| `admin` | `admin` |
| `lector` | `viewer` |
| `pared` | `wall` |
| `oro` | `gold` |
| `marfil` | `ivory` |
| `auto` | `auto` |
| `base` | `base` |
| `plus` | `plus` |
| `tresd` | `3d` |
| `fija` | `fixed` |
| `reserva` | `reservation` |
| `dhcp` | `dhcp` |
| `ninguna` | `none` |
| `ping` | `ping` |
| `tcp` | `tcp` |
| `fuente` | `source` |
| `tapo` | `tapo` |
| `dahua` | `dahua` |
| `onvif` | `onvif` |
| `rtsp` | `rtsp` |
| `puesto` | `set` |
| `falta` | `missing` |
| `nuevo` | `new` |
| `aprobado` | `approved` |
| `en_uso` | `in_use` |
| `retirado` | `retired` |
| `ok` | `ok` |
| `aviso` | `warning` |
| `caido` | `down` |
| `desconocido` | `unknown` |
| `enlace` | `link` |
| `nota` | `note` |
| `snmp` | `snmp` |
| `restconf` | `restconf` |
| `sistema` | `system` |
| `ipp` | `ipp` |
| `agente` | `agent` |
| `so` | `os` |
| `version` | `version` |
| `serie` | `serial` |
| `modelo` | `model` |
| `cable` | `cable` |
| `wifi` | `wifi` |
| `logico` | `logical` |
| `manual` | `manual` |
| `descubierto` | `discovered` |
| `puerto` | `port` |
| `ap` | `ap` |
| `luz` | `light` |
| `varios` | `several` |
| `fijos` | `fixed` |
| `internet` | `internet` |
| `switch` | `switch` |
| `cambio` | `change` |
| `ap_fuera` | `ap_away` |
| `ewc` | `ewc` |
| `syslog` | `syslog` |
| `bitácora` | `auditLog` |
| `problema` | `problem` |
| `revisar` | `review` |
| `info` | `info` |
| `2.4 GHz` | `2.4 GHz` |
| `5 GHz` | `5 GHz` |
| `6 GHz` | `6 GHz` |
| `buena` | `good` |
| `regular` | `regular` |
| `mala` | `bad` |
| `tplink` | `tplink` |
| `802.11ax` | `802.11ax` |
| `802.11ac` | `802.11ac` |
| `802.11n` | `802.11n` |
| `802.11a` | `802.11a` |
| `802.11g` | `802.11g` |
| `802.11b` | `802.11b` |
| `bloquear` | `block` |
| `desbloquear` | `unblock` |
| `a_mano` | `manual` |
| `del_controlador` | `from_controller` |
| `no_se_sabe` | `unknown` |
| `controlador` | `controller` |
| `otro_router` | `other_router` |
| `no_configurado` | `not_configured` |
| `listo` | `ready` |
| `no_contesta` | `not_answering` |
| `huella` | `fingerprint` |
| `llave` | `key` |
| `rechaza` | `reject` |
| `ilegible` | `unreadable` |
| `direccion` | `address` |
| `usuario` | `user` |
| `intocables` | `untouchables` |
| `en_curso` | `in_progress` |
| `hecha` | `done` |
| `fallo` | `failed` |
| `conectando` | `connecting` |
| `escribiendo` | `writing` |
| `sacando` | `ejecting` |
| `leyendo` | `reading` |
| `bloqueado` | `blocked` |
| `libre` | `free` |
| `no_aplica` | `not_applicable` |
| `se_pidio` | `requested` |
| `no_se_pudo` | `failed` |
| `sin_clientes` | `no_clients` |
| `sin_senal` | `no_signal` |
| `arriba` | `up` |
| `abajo` | `down` |
| `apagado` | `off` |
| `half` | `half` |
| `full` | `full` |
| `buscando` | `searching` |
| `entregando` | `delivering` |
| `falla` | `failure` |
| `prueba` | `test` |
| `otra falla` | `other_fault` |
| `?` | `?` |
| `conecta` | `connected` |
| `desconecta` | `disconnected` |
| `roaming` | `roaming` |
| `velocidad` | `speed` |
| `poe` | `poe` |
| `mac_nueva` | `new_mac` |
| `mac_movida` | `mac_moved` |
| `visto` | `seen` |
| `en espera` | `idle` |
| `preparando` | `preparing` |
| `laminando` | `laminating` |
| `iniciando` | `starting` |
| `imprimiendo` | `printing` |
| `en pausa` | `paused` |
| `terminada` | `finished` |
| `falló` | `failed` |
| `lista` | `ready` |
| `detenida` | `stopped` |
| `aplicado` | `applied` |
| `pendiente` | `pending` |
| `texto` | `text` |
| `json` | `json` |
| `binario` | `binary` |
| `boton` | `button` |
| `semanal` | `weekly` |
| `subido` | `uploaded` |
| `igual` | `same` |
| `cambia` | `change` |
| `quita` | `remove` |
| `agrega` | `add` |
| `apagar` | `off` |
| `prender` | `on` |
| `bounce` | `bounce` |
| `descripcion` | `description` |
| `vlan` | `vlan` |
| `poe_apagar` | `poe_off` |
| `poe_prender` | `poe_on` |
| `poe_reiniciar` | `poe_restart` |
| `probar_cable` | `cable_test` |
| `guardar` | `save` |
| `apagando` | `turningOff` |
| `esperando` | `waiting` |
| `prendiendo` | `turningOn` |
| `esperando_enlace` | `waiting_for_link` |
| `midiendo` | `measuring` |
| `guardando` | `saving` |
| `rechazada` | `rejected` |
| `sin_comprobar` | `unchecked` |
| `incompleto` | `incomplete` |
| `macs` | `macs` |
| `ws-discovery` | `ws-discovery` |
| `acciones` | `actions` |
| `plantillas` | `templates` |
| `respaldo` | `backup` |
| `bloqueos` | `blocks` |
| `configuracion` | `configuration` |
| `inventario` | `inventory` |
| `propio` | `own` |
| `al_dia` | `up_to_date` |
| `ip` | `ip` |
| `url` | `url` |
| `mac` | `mac` |
| `campos` | `fields` |
| `mapa` | `map` |
| `si` | `yes` |
| `image/png` | `image/png` |
| `image/jpeg` | `image/jpeg` |
| `image/svg+xml` | `image/svg+xml` |
| `leer_config` | `read_config` |
| `pc` | `pc` |
| `cadena` | `string` |
| `tonatiuh` | `tonatiuh` |
| `ya_esta` | `already_set` |
| `ahora` | `now` |
| `cdp` | `cdp` |
| `quedo` | `outcome` |
| `no_quedo` | `not_applied` |
| `se_deshizo` | `undone` |
| `distinto` | `different` |
| `deshecha` | `undone` |
| `aplicando` | `applying` |
| `esperando_vecino` | `waiting_for_neighbor` |
| `deshaciendo` | `undoing` |
| `comprobar` | `check` |
| `deshacer` | `undo` |
| `regresar` | `revert` |
| `darPorBueno` | `acceptPlan` |
| `alta` | `high` |
| `media` | `medium` |
| `baja` | `low` |
| `informativa` | `informational` |
| `otro` | `other` |
| `otros` | `others` |
| `accion` | `action` |
| `plan` | `plan` |
| `sesion` | `session` |
| `renglones` | `lines` |
| `guardado` | `saved` |
| `efecto` | `effect` |
| `revision` | `revision` |
| `evento` | `event` |
| `quien` | `who` |
| `desde` | `since` |
| `bloques` | `blocks` |
| `cuando` | `when` |
| `camaras` | `cameras` |
| `plano` | `floorPlan` |
| `presencia` | `presence` |
| `estados` | `states` |
| `cifra` | `number` |
| `grafica` | `chart` |
| `impresion` | `print` |
| `atender` | `serve` |
| `luna` | `moon` |
| `sol` | `sun` |
| `salir` | `logout` |
| `llegar` | `arrive` |
| `cine` | `cinema` |
| `comida` | `meal` |
| `trabajo` | `job` |
| `alerta` | `alert` |
| `una` | `once` |
| `lunes` | `monday` |
| `martes` | `tuesday` |
| `miercoles` | `wednesday` |
| `jueves` | `thursday` |
| `viernes` | `friday` |
| `sabado` | `saturday` |
| `domingo` | `sunday` |
| `no_se_hizo` | `not_done` |
| `proveedor` | `provider` |
| `casa` | `home` |
| `cliente` | `client` |
| `errores` | `errors` |
| `descartes` | `discards` |
| `senal` | `signal` |
| `se_degrada` | `degrades` |
| `estable` | `stable` |
| `mejora` | `improvement` |
| `cuarto` | `room` |
| `escalera` | `stairs` |
| `pasillo` | `hallway` |
| `terraza` | `terrace` |
| `cochera` | `garage` |
| `red` | `network` |
| `equipo` | `device` |
| `diagrama` | `diagram` |
| `piso` | `floor` |
| `maqueta` | `layout` |
| `programada` | `scheduledChange` |
| `silencio` | `silence` |
| `activa` | `active` |
| `por_confirmar` | `to_confirm` |
| `propia` | `own` |
| `tipica` | `typical` |
| `sandbox; default-src 'none'; style-src 'unsafe-inline'` | `sandbox; default-src 'none'; style-src 'unsafe-inline'` |
| `nosniff` | `nosniff` |

### api response names (11)

| Spanish | English |
|---|---|
| `E400` | `E400` |
| `E401` | `E401` |
| `E403` | `E403` |
| `E404` | `E404` |
| `E409` | `E409` |
| `E423` | `E423` |
| `E428` | `E428` |
| `E429` | `E429` |
| `E429Espera` | `E429Wait` |
| `E502` | `E502` |
| `E503` | `E503` |

### api extensions (2)

| Spanish | English |
|---|---|
| `x-roles` | `x-roles` |
| `x-pin` | `x-pin` |

## Live events (SSE)

### events file keys (3)

| Spanish | English |
|---|---|
| `version` | `version` |
| `reanudar` | `resume` |
| `eventos` | `events` |

### events (15)

| Spanish | English |
|---|---|
| `estado` | `state` |
| `trafico` | `traffic` |
| `wifi` | `wifi` |
| `puerto` | `port` |
| `inventario` | `inventory` |
| `accion` | `action` |
| `tarea` | `task` |
| `plan` | `plan` |
| `programada` | `scheduledChange` |
| `bloqueoWifi` | `wifiBlock` |
| `resumen` | `summary` |
| `bambu` | `bambu` |
| `internet` | `internet` |
| `fuente` | `source` |
| `latido` | `heartbeat` |

## Configuration and settings

### config keys (nucleo.json) (23)

| Spanish | English |
|---|---|
| `escucha` | `listen` |
| `hosts` | `hosts` |
| `puertas` | `trustedProxies` |
| `zona` | `timezone` |
| `datos` | `data` |
| `syslog` | `syslog` |
| `oui` | `oui` |
| `ancla` | `anchor` |
| `avisos` | `notices` |
| `ca` | `ca` |
| `ajustes` | `settings` |
| `carpeta` | `folder` |
| `mqtt` | `mqtt` |
| `destino` | `destination` |
| `destinatarios` | `recipients` |
| `dias` | `days` |
| `copias` | `archives` |
| `agentes` | `agents` |
| `interno` | `internal` |
| `socket` | `socket` |
| `llave` | `key` |
| `recolector` | `collector` |
| `ejecutor` | `executor` |

### config keys (recolector.json) (41)

| Spanish | English |
|---|---|
| `socket` | `socket` |
| `llave` | `key` |
| `nucleo` | `core` |
| `secretos` | `secrets` |
| `sombra` | `shadow` |
| `almacen` | `store` |
| `host` | `host` |
| `puerto` | `port` |
| `switch` | `switch` |
| `clave` | `key` |
| `switches` | `switches` |
| `url` | `url` |
| `huella` | `fingerprint` |
| `ewc` | `ewc` |
| `modem` | `modem` |
| `sondas` | `probes` |
| `internet` | `internet` |
| `velocidad` | `speed` |
| `descripcion` | `description` |
| `upnp` | `upnp` |
| `broker` | `broker` |
| `tema` | `topic` |
| `mac` | `mac` |
| `campos` | `fields` |
| `computadora` | `computer` |
| `ip` | `ip` |
| `impresora` | `printer` |
| `tplink` | `tplink` |
| `raiz` | `root` |
| `disco` | `disk` |
| `descubridor` | `discovery` |
| `ajustes` | `settings` |
| `servidor` | `server` |
| `bambu` | `bambu` |
| `go2rtc` | `go2rtc` |
| `fuentesCamaras` | `cameraSources` |
| `carpeta` | `folder` |
| `wsd` | `wsd` |
| `escucha` | `listen` |
| `topeMb` | `maxMb` |
| `syslog` | `syslog` |

### config keys (ejecutor.json) (17)

| Spanish | English |
|---|---|
| `socket` | `socket` |
| `llave` | `key` |
| `secretos` | `secrets` |
| `pin` | `pin` |
| `protegidos` | `protected` |
| `diario` | `journal` |
| `switch` | `switch` |
| `puerto` | `port` |
| `tftp` | `tftp` |
| `ipPropia` | `ownIp` |
| `lan` | `lan` |
| `vpn` | `vpn` |
| `servidor` | `server` |
| `bambu` | `bambu` |
| `direccion` | `address` |
| `ewc` | `ewc` |
| `switches` | `switches` |

### config keys (descubridor.json) (4)

| Spanish | English |
|---|---|
| `socket` | `socket` |
| `wsd` | `wsd` |
| `anunciar` | `announce` |
| `cadaS` | `intervalS` |

### site config keys (nucleo.json) (21)

| Spanish | English |
|---|---|
| `escucha` | `listen` |
| `hosts` | `hosts` |
| `puertas` | `trustedProxies` |
| `zona` | `timezone` |
| `datos` | `data` |
| `ajustes` | `settings` |
| `syslog` | `syslog` |
| `oui` | `oui` |
| `ancla` | `anchor` |
| `ca` | `ca` |
| `mqtt` | `mqtt` |
| `carpeta` | `folder` |
| `copias` | `archives` |
| `destino` | `destination` |
| `destinatarios` | `recipients` |
| `interno` | `internal` |
| `recolector` | `collector` |
| `socket` | `socket` |
| `llave` | `key` |
| `agentes` | `agents` |
| `ejecutor` | `executor` |

### site config keys (recolector.json) (16)

| Spanish | English |
|---|---|
| `socket` | `socket` |
| `llave` | `key` |
| `nucleo` | `core` |
| `secretos` | `secrets` |
| `sombra` | `shadow` |
| `almacen` | `store` |
| `ajustes` | `settings` |
| `host` | `host` |
| `raiz` | `root` |
| `disco` | `disk` |
| `wsd` | `wsd` |
| `carpeta` | `folder` |
| `go2rtc` | `go2rtc` |
| `syslog` | `syslog` |
| `escucha` | `listen` |
| `topeMb` | `maxMb` |

### site config keys (ejecutor.json) (9)

| Spanish | English |
|---|---|
| `socket` | `socket` |
| `llave` | `key` |
| `secretos` | `secrets` |
| `pin` | `pin` |
| `protegidos` | `protected` |
| `diario` | `journal` |
| `tftp` | `tftp` |
| `ipPropia` | `ownIp` |
| `lan` | `lan` |

### site config keys (descubridor.json) (4)

| Spanish | English |
|---|---|
| `socket` | `socket` |
| `wsd` | `wsd` |
| `anunciar` | `announce` |
| `cadaS` | `intervalS` |

### ajustes files (2)

| Spanish | English |
|---|---|
| `ajustes.json` | `settings.json` |
| `conectores.json` | `connectors.json` |

### ajustes/ajustes.json keys (4)

| Spanish | English |
|---|---|
| `idioma` | `language` |
| `velocidad` | `speed` |
| `proveedor` | `provider` |
| `casa` | `home` |

### ajustes/conectores.json keys (5)

| Spanish | English |
|---|---|
| `campos` | `fields` |
| `cambiado` | `changed` |
| `quien` | `who` |
| `descartado` | `dropped` |
| `bloques` | `blocks` |

### almacen files (7)

| Spanish | English |
|---|---|
| `conectores-secretos` | `connector-secrets` |
| `conectores-secretos.llave` | `connector-secrets.key` |
| `conectores-mayor.json` | `connector-largest.json` |
| `reloj.json` | `clock.json` |
| `tplink-bloqueo` | `tplink-lockout` |
| `bambu-cliente` | `bambu-client` |
| `velocidad` | `speedtest` |

## Between services (internal sockets)

### source ids (lectura) (16)

| Spanish | English |
|---|---|
| `switch` | `switch` |
| `ewc` | `ewc` |
| `vecinos` | `neighbors` |
| `sondas` | `probes` |
| `internet` | `internet` |
| `velocidad` | `speedtest` |
| `consumo` | `usage` |
| `computadora` | `computer` |
| `impresora` | `printer` |
| `host` | `host` |
| `observados` | `observed` |
| `camaras` | `cameras` |
| `syslog` | `syslog` |
| `bambu` | `bambu` |
| `agentes` | `agents` |
| `tplink` | `tplink` |

### collector→core JSON fields (lectura) (137)

| Spanish | English |
|---|---|
| `fuente` | `source` |
| `cuando` | `when` |
| `cadaS` | `intervalS` |
| `error` | `error` |
| `datos` | `data` |
| `objetivos` | `targets` |
| `emisores` | `senders` |
| `camaras` | `cameras` |
| `enVivo` | `live` |
| `agentes` | `agents` |
| `usuario` | `user` |
| `equipo` | `device` |
| `desde` | `since` |
| `pendiente` | `pending` |
| `leido` | `read` |
| `cpu` | `cpu` |
| `ram` | `ram` |
| `encendidoH` | `uptimeH` |
| `discos` | `disks` |
| `servicios` | `services` |
| `so` | `os` |
| `parches` | `patches` |
| `parchesRevisado` | `patchesCheckedAt` |
| `horaRara` | `clockSuspect` |
| `descartados` | `dropped` |
| `nombre` | `name` |
| `activo` | `active` |
| `ip` | `ip` |
| `tipo` | `type` |
| `puerto` | `port` |
| `canal` | `channel` |
| `flujo` | `stream` |
| `ruta` | `path` |
| `perfil` | `profile` |
| `sinSecreto` | `noSecret` |
| `clientes` | `clients` |
| `aps` | `aps` |
| `versiones` | `versions` |
| `mac` | `mac` |
| `ap` | `ap` |
| `ssid` | `ssid` |
| `banda` | `band` |
| `rssi` | `rssi` |
| `snr` | `snr` |
| `mbps` | `mbps` |
| `protocolo` | `protocol` |
| `flujos` | `streams` |
| `vlan` | `vlan` |
| `autenticacion` | `authentication` |
| `macRadio` | `radioMac` |
| `modelo` | `model` |
| `radios` | `radios` |
| `anchoMhz` | `widthMhz` |
| `encendido` | `on` |
| `usoCanal` | `channelUtilization` |
| `estaciones` | `stations` |
| `host` | `host` |
| `temperatura` | `temperature` |
| `poeUsadoW` | `poeUsedW` |
| `poePresupuestoW` | `poeBudgetW` |
| `encendidoS` | `uptimeS` |
| `stpCambios` | `stpChanges` |
| `vlans` | `vlans` |
| `puertos` | `ports` |
| `arp` | `arp` |
| `ips` | `ips` |
| `n` | `n` |
| `ifIndex` | `ifIndex` |
| `descripcion` | `description` |
| `estado` | `state` |
| `duplex` | `duplex` |
| `troncal` | `trunk` |
| `entradaBps` | `inBps` |
| `salidaBps` | `outBps` |
| `errores` | `errors` |
| `descartes` | `discards` |
| `segundos` | `seconds` |
| `poe` | `poe` |
| `vecino` | `neighbor` |
| `macs` | `macs` |
| `cambioHaceS` | `changedAgoS` |
| `clase` | `class` |
| `watts` | `watts` |
| `plataforma` | `platform` |
| `ok` | `ok` |
| `latenciaMs` | `latencyMs` |
| `perdidaPct` | `lossPct` |
| `enLinea` | `online` |
| `modem` | `modem` |
| `perdidaRecientePct` | `recentLossPct` |
| `bajadaMbps` | `downloadMbps` |
| `subidaMbps` | `uploadMbps` |
| `bajadaBps` | `downloadBps` |
| `subidaBps` | `uploadBps` |
| `disco` | `disk` |
| `ssh` | `ssh` |
| `pct` | `pct` |
| `tintas` | `inks` |
| `color` | `color` |
| `porcentaje` | `percentage` |
| `avance` | `progress` |
| `capa` | `layer` |
| `capas` | `layers` |
| `restanteS` | `remainingS` |
| `termina` | `ends` |
| `tarea` | `task` |
| `portada` | `cover` |
| `boquilla` | `nozzle` |
| `cama` | `bed` |
| `luz` | `light` |
| `ams` | `ams` |
| `humedadAms` | `amsHumidity` |
| `actual` | `current` |
| `objetivo` | `target` |
| `bandeja` | `tray` |
| `material` | `material` |
| `activa` | `active` |
| `esRaspberry` | `isRaspberryPi` |
| `bajoVoltajeAhora` | `undervoltageNow` |
| `bajoVoltajeDesdeArranque` | `undervoltageSinceBoot` |
| `frenadaAhora` | `throttledNow` |
| `frenadaDesdeArranque` | `throttledSinceBoot` |
| `discoLibreGb` | `diskFreeGb` |
| `discoPct` | `diskPct` |
| `ramPct` | `ramPct` |
| `carga` | `load` |
| `codec` | `codec` |
| `version` | `version` |
| `cableado` | `wired` |
| `invitado` | `guest` |
| `conectadoS` | `connectedS` |
| `guardados` | `saved` |
| `ajenos` | `foreign` |
| `configTopado` | `configCapped` |
| `equipos` | `devices` |
| `red` | `network` |
| `puerta` | `gateway` |

### internal socket routes (recolector) (10)

| Spanish | English |
|---|---|
| `/camaras/descubiertas` | `/cameras/discovered` |
| `/camaras/descubrir` | `/cameras/discover` |
| `/camaras/probar` | `/cameras/test` |
| `/conectores` | `/connectors` |
| `/conectores/secretos` | `/connectors/secrets` |
| `/conectores/heredados` | `/connectors/legacy` |
| `/conectores/{conector}/probar` | `/connectors/{connector}/test` |
| `/camaras/{equipo}/secreto` | `/cameras/{device}/secret` |
| `/ewc/config` | `/ewc/config` |
| `/bambu/portada` | `/bambu/cover` |

### internal JSON fields (recolector) (18)

| Spanish | English |
|---|---|
| `id` | `id` |
| `estado` | `state` |
| `falta` | `missing` |
| `error` | `error` |
| `mayorKb` | `largestKb` |
| `mayorKbDesde` | `largestKbSince` |
| `bloque` | `block` |
| `armado` | `armed` |
| `fallo` | `failed` |
| `ok` | `ok` |
| `duracionMs` | `durationMs` |
| `leido` | `read` |
| `tiempo` | `time` |
| `fuente` | `source` |
| `conteo` | `count` |
| `version` | `version` |
| `campos` | `fields` |
| `secretos` | `secrets` |

### internal socket routes (ejecutor) (19)

| Spanish | English |
|---|---|
| `/switches` | `/switches` |
| `/salud` | `/health` |
| `/pin` | `/pin` |
| `/pin/fijar` | `/pin/set` |
| `/acciones` | `/actions` |
| `/luz` | `/light` |
| `/acciones/{id}` | `/actions/{id}` |
| `/planes` | `/plans` |
| `/planes/{id}` | `/plans/{id}` |
| `/permisos` | `/permissions` |
| `/permisos/{id}` | `/permissions/{id}` |
| `/permisos/{id}/correr` | `/permissions/{id}/run` |
| `/wifi` | `/wifi` |
| `/wifi/puesto` | `/wifi/set` |
| `/wifi/cambios/{id}` | `/wifi/changes/{id}` |
| `/disponibles` | `/available` |
| `/protegidos` | `/protected` |
| `/config` | `/config` |
| `/config/{cual}` | `/config/{which}` |

### core↔executor JSON fields (ordenes) (67)

| Spanish | English |
|---|---|
| `id` | `id` |
| `accion` | `action` |
| `mac` | `mac` |
| `pin` | `pin` |
| `origen` | `origin` |
| `confirmado` | `confirmed` |
| `fase` | `phase` |
| `paso` | `step` |
| `quedo` | `outcome` |
| `sesion` | `session` |
| `detalle` | `detail` |
| `textos` | `texts` |
| `inicio` | `start` |
| `fin` | `end` |
| `duraS` | `durationS` |
| `crudo` | `raw` |
| `tipo` | `type` |
| `marca` | `brand` |
| `nombre` | `name` |
| `porque` | `why` |
| `estado` | `state` |
| `faltan` | `missing` |
| `leido` | `read` |
| `excluidos` | `excluded` |
| `intocables` | `untouchables` |
| `motivoNo` | `whyNot` |
| `maximo` | `max` |
| `quedan` | `remain` |
| `libre` | `free` |
| `enCurso` | `inProgress` |
| `encendida` | `on` |
| `switch` | `switch` |
| `puerto` | `port` |
| `valor` | `value` |
| `antes` | `before` |
| `despues` | `after` |
| `quien` | `who` |
| `programada` | `scheduledChange` |
| `acciones` | `actions` |
| `aviso` | `warning` |
| `limitadas` | `limited` |
| `noAplica` | `notApplicable` |
| `programables` | `schedulable` |
| `noProgramable` | `notSchedulable` |
| `motivo` | `reason` |
| `bloquea` | `blocks` |
| `vpnBloquea` | `vpnBlocks` |
| `enlace` | `link` |
| `renglon` | `line` |
| `si` | `yes` |
| `cambios` | `changes` |
| `vecino` | `neighbor` |
| `vecinoS` | `neighborS` |
| `parte` | `part` |
| `quiero` | `want` |
| `cuando` | `when` |
| `ok` | `ok` |
| `hechos` | `done` |
| `escrituras` | `writes` |
| `zona` | `timezone` |
| `creado` | `created` |
| `descripcion` | `description` |
| `ultima` | `last` |
| `enLista` | `listed` |
| `huella` | `fingerprint` |
| `revocado` | `revoked` |
| `tocaba` | `due` |

### internal socket routes (descubridor) (1)

| Spanish | English |
|---|---|
| `/observados` | `/observed` |

## SQLite

### SQLite databases (2)

| Spanish | English |
|---|---|
| `operacion` | `operations` |
| `series` | `series` |

### SQLite migration files (9)

Published migrations are never rewritten: the rename is a new migration (0007) that renames tables and columns. The file names in this table are for new migrations only.

| Spanish | English |
|---|---|
| `backend/internal/migraciones/operacion/0001_base.sql` | `backend/internal/migrations/operations/0001_base.sql` |
| `backend/internal/migraciones/operacion/0002_inventario.sql` | `backend/internal/migrations/operations/0002_inventario.sql` |
| `backend/internal/migraciones/operacion/0003_respaldos_acciones.sql` | `backend/internal/migrations/operations/0003_respaldos_acciones.sql` |
| `backend/internal/migraciones/operacion/0004_contrato11.sql` | `backend/internal/migrations/operations/0004_contrato11.sql` |
| `backend/internal/migraciones/operacion/0005_pared.sql` | `backend/internal/migrations/operations/0005_pared.sql` |
| `backend/internal/migraciones/operacion/0006_revisiones_podadas.sql` | `backend/internal/migrations/operations/0006_revisiones_podadas.sql` |
| `backend/internal/migraciones/series/0001_base.sql` | `backend/internal/migrations/series/0001_base.sql` |
| `backend/internal/migraciones/series/0002_estados.sql` | `backend/internal/migrations/series/0002_estados.sql` |
| `backend/internal/migraciones/series/0003_importaciones.sql` | `backend/internal/migrations/series/0003_importaciones.sql` |

### SQLite tables (30)

| Spanish | English |
|---|---|
| `usuarios` | `users` |
| `llaves_pared` | `wall_keys` |
| `sesiones` | `sessions` |
| `asientos` | `audit_entries` |
| `ajustes` | `settings` |
| `equipos` | `devices` |
| `interfaces` | `interfaces` |
| `enlaces` | `links` |
| `diagramas` | `diagrams` |
| `pisos` | `floors` |
| `revisiones` | `revisions` |
| `respaldos` | `backups` |
| `respaldo_intentos` | `backup_attempts` |
| `acciones` | `actions` |
| `respaldos_nueva` | `backups_new` |
| `aparatos` | `user_devices` |
| `revisiones_podadas` | `pruned_revisions` |
| `muestras` | `samples` |
| `eventos` | `events` |
| `vistos` | `seen` |
| `presentes` | `present` |
| `puertos_muestras` | `port_samples` |
| `puertos_estado` | `port_state` |
| `mac_puerto` | `mac_port` |
| `muestras_cable` | `cable_samples` |
| `metricas` | `metrics` |
| `metricas_hora` | `hourly_metrics` |
| `estados` | `states` |
| `caidas_internet` | `internet_outages` |
| `importaciones` | `imports` |

### SQLite columns (97)

| Spanish | English |
|---|---|
| `id` | `id` |
| `usuario` | `user` |
| `nombre` | `name` |
| `rol` | `role` |
| `activo` | `active` |
| `clave` | `key` |
| `ultima_entrada` | `last_login` |
| `preferencias` | `preferences` |
| `creado` | `created` |
| `huella` | `fingerprint` |
| `creada` | `created` |
| `ultima` | `last` |
| `revocada` | `revoked` |
| `llave` | `key` |
| `desde` | `since` |
| `aparato` | `device` |
| `inicio` | `start` |
| `n` | `n` |
| `cuando` | `at` |
| `quien` | `who` |
| `que` | `what` |
| `objeto` | `object` |
| `antes` | `before` |
| `despues` | `after` |
| `ok` | `ok` |
| `detalle` | `detail` |
| `hash` | `hash` |
| `valor` | `value` |
| `tipo` | `type` |
| `icono` | `icon` |
| `modelo` | `model` |
| `dueno` | `owner` |
| `notas` | `notes` |
| `etapa` | `stage` |
| `lugar` | `location` |
| `vigilancia` | `monitoring` |
| `rol_red` | `network_role` |
| `flujos` | `streams` |
| `reemplaza_a` | `replaces` |
| `etapa_previa` | `previous_stage` |
| `revision` | `revision` |
| `equipo` | `device` |
| `mac` | `mac` |
| `modo_ip` | `ip_mode` |
| `ip_esperada` | `expected_ip` |
| `orden` | `position` |
| `a` | `a` (enlaces: a link's end) / `to_value` (eventos; `to` is an SQL keyword) |
| `a_puerto` | `a_port` |
| `b` | `b` |
| `b_puerto` | `b_port` |
| `origen` | `origin` |
| `titulo` | `title` |
| `nodos` | `nodes` |
| `grupos` | `groups` |
| `altura_cm` | `height_cm` |
| `muros` | `wall_segments` |
| `cuartos` | `rooms` |
| `grupo` | `group_id` |
| `objeto_id` | `object_id` |
| `resumen` | `summary` |
| `deshecha` | `undone` |
| `deshace` | `undoes` |
| `archivo` | `file` |
| `bytes` | `bytes` |
| `tomado` | `taken` |
| `suma` | `sum` |
| `accion` | `action` |
| `puerto` | `port` |
| `fase` | `phase` |
| `fin` | `end` |
| `dibujo` | `drawing` |
| `ancho_cm` | `width_cm` |
| `fondo_cm` | `depth_cm` |
| `fondo` | `background` |
| `hasta` | `until` |
| `ap` | `ap` |
| `ssid` | `ssid` |
| `banda` | `band` |
| `canal` | `channel` |
| `rssi` | `rssi` |
| `snr` | `snr` |
| `mbps` | `mbps` |
| `ip` | `ip` |
| `ts` | `ts` |
| `de` | `from_value` |
| `primera` | `first` |
| `donde` | `location` |
| `segundos` | `seconds` |
| `entrada_bps` | `in_bps` |
| `salida_bps` | `out_bps` |
| `errores` | `errors` |
| `descartes` | `discards` |
| `estado` | `state` |
| `poe` | `poe` |
| `min` | `min` |
| `prom` | `avg` |
| `max` | `max` |

### SQLite indexes (12)

| Spanish | English |
|---|---|
| `sesiones_ultima` | `sessions_last_login` |
| `interfaces_equipo` | `interfaces_device` |
| `interfaces_mac` | `interfaces_mac` |
| `revisiones_objeto` | `revisions_object` |
| `revisiones_grupo` | `revisions_group` |
| `muestras_hasta` | `samples_until` |
| `eventos_ts` | `events_ts` |
| `eventos_objeto` | `events_object` |
| `puertos_muestras_ts` | `port_samples_ts` |
| `muestras_cable_hasta` | `cable_samples_until` |
| `metricas_hasta` | `metrics_until` |
| `metricas_hora_ts` | `hourly_metrics_ts` |

## CLI

### CLI commands (release/tonatiuh) (10)

Release owns `release/tonatiuh`; listed here for coordination. The Spanish names stay as hidden aliases until 1.0 (design §A.6).

| Spanish | English |
|---|---|
| `instalar` | `install` |
| `desinstalar` | `uninstall` |
| `estado` | `status` |
| `registro` | `logs` |
| `recuperar` | `recover` |
| `limitar` | `limit` |
| `crear-admin` | `create-admin` |
| `respaldar` | `backup` |
| `copiar` | `archive` |
| `actualizar` | `update` |

### CLI flags (release/tonatiuh) (48)

Only the Spanish flags change; flags of external tools (`--no-deps`, `--env-file`…) stay.

| Spanish | English |
|---|---|
| `--plan` | `--plan` |
| `--si` | `--yes` |
| `--raiz` | `--root` |
| `--puerto-https` | `--https-port` |
| `--puerto-http` | `--http-port` |
| `--puerto-syslog` | `--syslog-port` |
| `--puerto-webrtc` | `--webrtc-port` |
| `--puerto-mqtt` | `--mqtt-port` |
| `--puerto-mqtt-agentes` | `--agents-mqtt-port` |
| `--instalar-motor` | `--install-engine` |
| `--cortafuegos` | `--firewall` |
| `--avahi` | `--avahi` |
| `--borrar-datos` | `--delete-data` |
| `--limitar` | `--limit` |
| `--state` | `--state` |
| `--format` | `--format` |
| `--no-install-recommends` | `--no-install-recommends` |
| `--qf` | `--qf` |
| `--setopt` | `--setopt` |
| `--non-interactive` | `--non-interactive` |
| `--no-recommends` | `--no-recommends` |
| `--noconfirm` | `--noconfirm` |
| `--proto` | `--proto` |
| `--print-architecture` | `--print-architecture` |
| `--now` | `--now` |
| `--rm` | `--rm` |
| `--user` | `--user` |
| `--entrypoint` | `--entrypoint` |
| `--env-file` | `--env-file` |
| `--wait` | `--wait` |
| `--query-port` | `--query-port` |
| `--permanent` | `--permanent` |
| `--add-port` | `--add-port` |
| `--reload` | `--reload` |
| `--dport` | `--dport` |
| `--comment` | `--comment` |
| `--dst-type` | `--dst-type` |
| `--quiet` | `--quiet` |
| `--ctstate` | `--ctstate` |
| `--test` | `--test` |
| `--whatprovides` | `--whatprovides` |
| `--remove-orphans` | `--remove-orphans` |
| `--filter` | `--filter` |
| `--remove-port` | `--remove-port` |
| `--clean-deps` | `--clean-deps` |
| `--no-deps` | `--no-deps` |
| `--network` | `--network` |
| `--tail` | `--tail` |

### CLI flags (nucleo) (13)

| Spanish | English |
|---|---|
| `-config` | `-config` |
| `-crear-admin` | `-create-admin` |
| `-importar` | `-import` |
| `-casa` | `-home` |
| `-protegidos` | `-protected` |
| `-historial` | `-import-history` |
| `-historial-ha` | `-import-ha-history` |
| `-respaldos-previos` | `-import-config-backups` |
| `-maqueta` | `-layout` |
| `-reanclar` | `-reanchor` |
| `-verificar-exportada` | `-verify-exported` |
| `-visto` | `-seen` |
| `-verificar` | `-verify` |

### CLI flags (recolector) (3)

| Spanish | English |
|---|---|
| `-config` | `-config` |
| `-syslog-previo` | `-import-syslog` |
| `-tplink-una-vez` | `-tplink-once` |

### CLI flags (ejecutor) (2)

| Spanish | English |
|---|---|
| `-config` | `-config` |
| `-nuevo-pin` | `-new-pin` |

### CLI flags (descubridor) (1)

| Spanish | English |
|---|---|
| `-config` | `-config` |

## Host, containers and environment

### host folders (/opt/tonatiuh) (20)

| Spanish | English |
|---|---|
| `secretos` | `secrets` |
| `datos` | `data` |
| `ancla` | `anchor` |
| `copias` | `archives` |
| `agentes` | `agents` |
| `mqtt` | `mqtt` |
| `ajustes` | `settings` |
| `pin` | `pin` |
| `wsd` | `wsd` |
| `almacen` | `store` |
| `ejecutor` | `executor` |
| `puerta` | `edge` |
| `mosquitto` | `mosquitto` |
| `syslog` | `syslog` |
| `config` | `config` |
| `compose` | `compose` |
| `datos/fondos` | `data/backgrounds` |
| `datos/importaciones` | `data/imports` |
| `datos/respaldos` | `data/backups` |
| `datos/copia-en-preparacion` | `data/archive-staging` |

### host files (16)

| Spanish | English |
|---|---|
| `tonatiuh.env` | `tonatiuh.env` |
| `datos/operacion.db` | `data/operations.db` |
| `datos/series.db` | `data/series.db` |
| `datos/primer-arranque.txt` | `data/first-run.txt` |
| `datos/primer-arranque.json` | `data/first-run.json` |
| `datos/reloj.json` | `data/clock.json` |
| `config/protegidos.json` | `config/protected.json` |
| `ejecutor/acciones.jsonl` | `executor/actions.jsonl` |
| `pin/pin.env` | `pin/pin.env` |
| `agentes/agentes.json` | `agents/agents.json` |
| `agentes/agentes.passwd` | `agents/agents.passwd` |
| `agentes/agentes.acl` | `agents/agents.acl` |
| `agentes/aplicado.json` | `agents/applied.json` |
| `copias/pedir` | `archives/request` |
| `avisos/copias.json` | `notices/archives.json` |
| `bitacora-vista.json` | `audit-log-seen.json` |

### tonatiuh.env and compose variables (17)

| Spanish | English |
|---|---|
| `IP_LAN` | `IP_LAN` |
| `PUERTO_HTTP` | `HTTP_PORT` |
| `PUERTO_HTTPS` | `HTTPS_PORT` |
| `PUERTO_MQTT` | `MQTT_PORT` |
| `PUERTO_MQTT_AGENTES` | `AGENTS_MQTT_PORT` |
| `PUERTO_SYSLOG` | `SYSLOG_PORT` |
| `PUERTO_WEBRTC` | `WEBRTC_PORT` |
| `RED_BASE` | `NETWORK_BASE` |
| `RED_LAN` | `LAN_NETWORK` |
| `TZ` | `TZ` |
| `NOMBRE` | `NAME` |
| `DOS_PUNTOS_HTTPS` | `HTTPS_COLON` |
| `SELINUX_TMPFS` | `SELINUX_TMPFS` |
| `LIMITAR` | `LIMIT` |
| `TONATIUH_RAIZ` | `TONATIUH_ROOT` |
| `TONATIUH_VERSION` | `TONATIUH_VERSION` |
| `TONATIUH_REINICIO` | `TONATIUH_RESTART` |

### compose services (7)

| Spanish | English |
|---|---|
| `puerta` | `edge` |
| `nucleo` | `core` |
| `descubridor` | `discovery` |
| `recolector` | `collector` |
| `ejecutor` | `executor` |
| `go2rtc` | `go2rtc` |
| `mosquitto` | `mosquitto` |

### images (7)

| Spanish | English |
|---|---|
| `tonatiuh-producto/puerta` | `tonatiuh-product/edge` |
| `tonatiuh-producto/nucleo` | `tonatiuh-product/core` |
| `tonatiuh-producto/descubridor` | `tonatiuh-product/discovery` |
| `tonatiuh-producto/recolector` | `tonatiuh-product/collector` |
| `tonatiuh-producto/ejecutor` | `tonatiuh-product/executor` |
| `tonatiuh-producto/go2rtc` | `tonatiuh-product/go2rtc` |
| `tonatiuh-producto/mosquitto` | `tonatiuh-product/mosquitto` |

### compose networks (7)

| Spanish | English |
|---|---|
| `entrada` | `in` |
| `interna` | `internal` |
| `lectura` | `reading` |
| `escritura` | `write` |
| `video` | `video` |
| `mqtt` | `mqtt` |
| `mqtt-lan` | `mqtt-lan` |

### compose volumes (5)

| Spanish | English |
|---|---|
| `zocalo-nucleo` | `core-socket` |
| `zocalo-recolector` | `collector-socket` |
| `zocalo-ejecutor` | `executor-socket` |
| `zocalo-video` | `video-socket` |
| `zocalo-descubridor` | `discovery-socket` |

### container mount points (23)

| Spanish | English |
|---|---|
| `/data` | `/data` |
| `/run/video` | `/run/video` |
| `/datos` | `/data` |
| `/etc/tonatiuh/nucleo.json` | `/etc/tonatiuh/core.json` |
| `/run/secretos` | `/run/secrets` |
| `/run/nucleo` | `/run/core` |
| `/ancla` | `/anchor` |
| `/syslog` | `/syslog` |
| `/agentes` | `/agents` |
| `/mqtt` | `/mqtt` |
| `/ajustes` | `/settings` |
| `/copias` | `/archives` |
| `/run/recolector` | `/run/collector` |
| `/run/ejecutor` | `/run/executor` |
| `/etc/tonatiuh/descubridor.json` | `/etc/tonatiuh/discovery.json` |
| `/wsd` | `/wsd` |
| `/run/descubridor` | `/run/discovery` |
| `/etc/tonatiuh/recolector.json` | `/etc/tonatiuh/collector.json` |
| `/almacen` | `/store` |
| `/etc/tonatiuh/ejecutor.json` | `/etc/tonatiuh/executor.json` |
| `/estado` | `/state` |
| `/pin` | `/pin` |
| `/mosquitto/data` | `/mosquitto/data` |

### environment variables (18)

| Spanish | English |
|---|---|
| `TONATIUH_CACHE` | `TONATIUH_CACHE` |
| `TONATIUH_PRUEBA` | `TONATIUH_TEST` |
| `TONATIUH_PRIVADOS` | `TONATIUH_PRIVATE_TERMS` |
| `TONATIUH_LISTA_NEGRA` | `TONATIUH_BLOCKLIST` |
| `TONATIUH_RAIZ` | `TONATIUH_ROOT` |
| `TONATIUH_SISTEMA` | `TONATIUH_SYSROOT` |
| `TONATIUH_TTY` | `TONATIUH_TTY` |
| `TONATIUH_MOTOR` | `TONATIUH_ENGINE` |
| `TONATIUH_VERSION` | `TONATIUH_VERSION` |
| `TONATIUH_DELEGADO` | `TONATIUH_DELEGATED` |
| `TONATIUH_REINICIO` | `TONATIUH_RESTART` |
| `TONATIUH_SIN_RED` | `TONATIUH_OFFLINE` |
| `TONATIUH_IMAGENES` | `TONATIUH_IMAGES` |
| `TONATIUH_SALIDA` | `TONATIUH_OUTPUT` |
| `TONATIUH_SELLOS` | `TONATIUH_SEALS` |
| `TFTP_PUBLICADO` | `TFTP_PUBLISHED` |
| `TZ` | `TZ` |
| `PARIDAD_ESCRIBIR` | `PARITY_WRITE` |

## Go

### Go packages (backend/internal) (62)

One lowercase word, as Go wants. Test doubles: `*falso` → `fake*`.

| Spanish | English |
|---|---|
| `acciones` | `actions` |
| `agenda` | `scheduler` |
| `agentes` | `agents` |
| `api` | `api` |
| `arranque` | `bootstrap` |
| `atomico` | `atomic` |
| `auditoria` | `audit` |
| `bambu` | `bambu` |
| `base` | `db` |
| `bitacora` | `auditlog` |
| `bloqueos` | `blocks` |
| `conector` | `connector` |
| `controlador` | `controller` |
| `descubre` | `discover` |
| `ejecutor` | `executor` |
| `eventos` | `events` |
| `fallo` | `fault` |
| `firma` | `signing` |
| `fondo` | `background` |
| `ids` | `ids` |
| `importador` | `importer` |
| `informes` | `reports` |
| `integracion` | `integration` |
| `inventario` | `inventory` |
| `lectura` | `reading` |
| `linea` | `timeline` |
| `mantenimiento` | `maintenance` |
| `migraciones` | `migrations` |
| `mqtt` | `mqtt` |
| `onvif` | `onvif` |
| `ordenes` | `orders` |
| `oui` | `oui` |
| `paneles` | `panels` |
| `plantillas` | `templates` |
| `previo` | `legacy` |
| `primer` | `firstrun` |
| `programadas` | `scheduled` |
| `recolector` | `collector` |
| `registro` | `logging` |
| `reloj` | `clock` |
| `respaldos` | `backups` |
| `rtsp` | `rtsp` |
| `series` | `series` |
| `servidor` | `server` |
| `sesiones` | `sessions` |
| `snmp` | `snmp` |
| `syslogred` | `syslogd` |
| `tareas` | `tasks` |
| `textos` | `texts` |
| `versiones` | `versions` |
| `vivo` | `live` |
| `wifi` | `wifi` |
| `wsd` | `wsd` |
| `controlador/ewcfalso` | `controller/fakeewc` |
| `modulos/casa` | `modules/home` |
| `modulos/cisco` | `modules/cisco` |
| `modulos/red` | `modules/net` |
| `modulos/tplink` | `modules/tplink` |
| `mqtt/brokerfalso` | `mqtt/fakebroker` |
| `onvif/onviffalso` | `onvif/fakeonvif` |
| `snmp/agentefalso` | `snmp/fakeagent` |
| `textos/catalogo` | `texts/catalog` |

### Go commands (backend/cmd) (4)

| Spanish | English |
|---|---|
| `descubridor` | `discovery` |
| `ejecutor` | `executor` |
| `nucleo` | `core` |
| `recolector` | `collector` |

## Persisted: needs migration or compatibility

What already exists on users' machines (0.3.x installs) or on other computers. `tonatiuh update` migrates the first group (design §A.4:
backup first, and back to the previous version **with its data** if anything fails); the second group stays readable in both forms until 1.0
(§A.5–A.6). The English names are in the tables above.

### Migrated by `tonatiuh update` (0.3.x → 0.4)

| What | Where | What the migration does |
|---|---|---|
| Configuration keys | `/opt/tonatiuh/config/{nucleo,recolector,ejecutor,descubridor}.json` (tables «config keys», «site config keys») | Rewrites each file with the English keys; unknown keys stop the update (the config readers reject unknown fields). |
| Settings | `ajustes/ajustes.json` (keys and the values `idioma`, `velocidad`…), `ajustes/conectores.json` (keys, **connector ids** as map keys, **connector field names** inside each block) | Rewritten; the folder itself is renamed (`ajustes` → `settings`) together with the compose mount. |
| Secrets | `secretos/*.env` (names like `SW_USUARIO`, `EWC_CONTRASENA`), the collector store (`almacen/conectores-secretos` and its key, encrypted: **names inside** the encrypted map) | Secret **names** are renamed, values untouched; the store is decrypted and re-encrypted with the same key, in place, all or nothing. |
| Store marks | `almacen/` files (`conectores-mayor.json`, `tplink-bloqueo`, `bambu-cliente`, `velocidad`, `reloj.json`) | Renamed; their JSON keys rewritten. |
| Host folders and files | `/opt/tonatiuh/{datos,ajustes,almacen,secretos,copias,ancla,agentes,ejecutor,puerta,pin,…}`, `datos/{operacion,series}.db`, `primer-arranque.*`, `protegidos.json`, `acciones.jsonl`, `pin.env`, `avisos/copias.json` | Renamed with the compose file in the same step. `protegidos.json` keys rewritten. |
| `tonatiuh.env` and compose variables | `PUERTO_*`, `RED_*`, `NOMBRE`, `LIMITAR`, `TONATIUH_*` | Rewritten by Release's update. |
| Images, services, volumes, networks | `tonatiuh-producto/*` images, compose services, `zocalo-*` volumes, `entrada/interna/lectura/escritura` networks | New images are loaded and the old ones removed, as `update` already does per version. |
| SQLite schema | `operacion.db` and `series.db`: tables, columns, indexes, `CHECK` lists (`rol IN ('admin','lector')`, `etapa`, `modo_ip`, `fase`, `origen`, `objeto`…) | A **new** migration (0007 in each database; published migrations are never rewritten) renames tables and columns and rebuilds the tables whose `CHECK` lists change. |
| Values stored in SQLite | enum values in rows (`rol`, `etapa`, `modo_ip`, `fase`, `tipo`, `origen`, `revisiones.objeto`, series `eventos.tipo` such as `mac_nueva`, `conecta`; `estados.estado`), JSON kept in columns with Spanish keys (`equipos.lugar/vigilancia/rol_red/flujos`, `usuarios.preferencias`, `pisos.muros/cuartos/dibujo/fondo`, `diagramas.nodos/grupos`, `acciones` details, `importaciones`) | Rewritten by the same migration, row by row, in one transaction per database. |
| Revision snapshots | `revisiones.antes/despues` (whole device/link/diagram JSON, Spanish keys) | Rewritten too, so «undo» of an old revision restores English data. |
| Device configuration backups | `datos/respaldos/` (files) and their rows | Only the folder and rows move; the files are the switches' own text, untouched. |

### Kept readable in both forms (not rewritten)

| What | Why it can't be rewritten | Compatibility |
|---|---|---|
| Audit log (`asientos`: `que`, `detalle`, `antes`, `despues`) | It is hash-chained and anchored outside the database: rewriting any entry breaks the chain on purpose. | Old entries stay in Spanish; the API maps the known `que` values to English keys when it reads them (`valores.yaml` keeps both). New entries are written in English. |
| Exported files (`GET /ajustes/exportar`, format 1) and pre-import copies in `datos/importaciones/` | They live on users' computers. | Import accepts format 1 (Spanish field names) and the new format 2 (English) until 1.0; export writes format 2. |
| Encrypted archives (`copias/*.tar.gz.age`) and `tonatiuh respaldar` backups | Taken before the update, on NAS/USB. | Restoring an old archive runs the same 0.3 → 0.4 migration after unpacking. |
| Agents already installed on PCs | MQTT topic `tonatiuh/agente/{usuario}/estado`, user `agente-<hex>`, payload v1 (`enviado`, `encendido_h`, `discos`, `libre_gb`, `servicios`, `activo`, `so`, `parches`, `pendientes`, `revisado`) and the legacy flat format (`disco_c`, `sshd`…) | The core reads v1 and v2 until 1.0 (design §A.5). v2 topic and fields per this glossary; the broker ACL allows both topics for each agent. Usernames stay as they are (they are credentials). |
| Host side of the agents | `agentes/agentes.json`, `agentes.passwd`, `agentes.acl`, `aplicado.json` (read by the host's mosquitto setup) | Renamed by `update` together with the host script (Release); the ACL lists both topics. |
| CLI | `tonatiuh instalar/desinstalar/estado/registro/recuperar/limitar/crear-admin/respaldar/copiar/actualizar` and their flags | English commands; the Spanish ones stay as hidden aliases until 1.0 (design §A.6). |
| Environment variables set by users or CI | `TONATIUH_RAIZ`, `TONATIUH_MOTOR`, `TONATIUH_VERSION`, `TONATIUH_LISTA_NEGRA`… | Both names read until 1.0; the English one wins. |
| Wall screens already paired | Their key and saved preferences in the browser (`localStorage`, Frontend) | Frontend reads the old keys once and writes the new ones. |
| Bookmarks and integrations on the API | `/api/v1/*` paths | No double API (design §A.3): breaking change, said in the release notes. |

## Added during phase A

Boundary names the first extraction missed, and decisions taken while renaming. They follow the same rules as the tables above.

### Roles (`x-roles`) and shared API parameters

| Spanish | English |
|---|---|
| `admin` | `admin` |
| `lector` | `viewer` |
| `pared` | `wall` |
| `publico` | `public` |
| `ClaveSwitch` (components/parameters) | `SwitchKey` |
| `IdConector` | `ConnectorId` |
| `Pin` | `Pin` |
| `PinOpcional` | `OptionalPin` |

### API error codes (`error.code`)

Most codes are the last segment of their text key and follow the «text keys» table (`no_existe` → `not_found`, `ocupado` → `busy`,
`sin_datos` → `no_data`…). The rest:

| Spanish | English |
|---|---|
| `sin_sesion` | `no_session` |
| `sin_permiso` | `no_permission` |
| `codigo_vencido` | `code_expired` |
| `demasiados_intentos` | `too_many_attempts` |
| `pin_bloqueado` | `pin_blocked` |
| `pin_puesto` | `pin_already_set` |
| `falta_confirmar` | `confirm_missing` |
| `equipo_no_responde` | `device_not_responding` |
| `enlace_repetido` | `duplicate_link` |
| `usuario_repetido` | `duplicate_user` |
| `firma`, `firma_vieja`, `firma_repetida` | `signature`, `signature_old`, `signature_replayed` |
| `no_se_puede` | `cannot` |

### HTTP headers

| Spanish | English |
|---|---|
| `X-Id-Peticion` | `X-Request-Id` |
| `X-Tonatiuh-Firma` (between services) | `X-Tonatiuh-Signature` |

### Agents: protocol v2

| | v1 (0.3, read until 1.0) | v2 (0.4) |
|---|---|---|
| Topic | `tonatiuh/agente/{usuario}/estado` | `tonatiuh/agent/{user}/state` |
| `v` | `1` | `2` |
| Fields | `enviado`, `encendido_h`, `discos[{nombre, pct, libre_gb}]`, `servicios[{nombre, activo}]`, `so{nombre, version}`, `parches{pendientes, revisado}` | `sent`, `uptime_h`, `disks[{name, pct, free_gb}]`, `services[{name, active}]`, `os{name, version}`, `patches{pending, reviewed}` |
| Legacy flat format (connector `pc`) | `disco_c`, `disco_e`, `encendido_h`, `sshd` («activo») | `disk_c`, `disk_e`, `uptime_h`, `sshd` (both read) |

Each topic carries its own version: a v2 message on the v1 topic (or the other way round) is ignored. The broker ACL allows both topics
for each agent. Usernames (`agente-<hex>`) stay: they are credentials.

### Metric keys (stored in `series.db`, `GET /operations/metrics/{key}`)

| Spanish | English |
|---|---|
| `net.bajada`, `net.subida` | `net.download`, `net.upload` |
| `net.consumo_bajada`, `net.consumo_subida` | `net.usage_download`, `net.usage_upload` |
| `net.latencia`, `net.perdida` | `net.latency`, `net.loss` |
| `net.puerta.latencia`, `net.puerta.perdida` | `net.gateway.latency`, `net.gateway.loss` |
| `net.proveedor_falla` | `net.provider_outage` |
| `host.bajo_voltaje`, `host.temperatura`, `sw.temperatura` | `host.undervoltage`, `host.temperature`, `sw.temperature` |
| `tplink.medido` | `tplink.measured` |
| suffixes `.entrada`, `.salida`, `.descartes` | `.in`, `.out`, `.discards` |
| suffixes `.clientes`, `.uso_canal`, `.poe_uso_w`, `.latencia`, `.perdida` | `.clients`, `.channel_utilization`, `.poe_used_w`, `.latency`, `.loss` |

Port names, AP names and device ids inside a key are data and stay as they are (`sw.Gi0/9.in`, `ap.North.5.channel_utilization`).

### Settings table keys (`operations.db`, `settings.key`)

| Spanish | English |
|---|---|
| `red` | `network` |
| `acerca desde`, `version desde` | `about since`, `version since` |
| `agente <id>`, `bloqueo <id>`, `ficha <id>`, `programada <id>` | `agent <id>`, `block <id>`, `profile <id>`, `scheduled_change <id>` |
| `pared panel <key>`, `paneles <user>`, `silencio <device> <finding>` | `wall panel <key>`, `panels <user>`, `silence <device> <finding>` |
| `plan <port>`, `version <id>` | unchanged |

### SQLite, decisions

| Spanish | English | Why |
|---|---|---|
| `cuando` (columns) | `at` | `when` is an SQL keyword |
| `grupo` (revisions) | `group_id` | `group` is an SQL keyword |
| `orden` (interfaces, floors) | `position` | `order` is an SQL keyword |
| `donde` (seen) | `location` | `where` is an SQL keyword |
| `muros` (floors) | `wall_segments` | columns are snake_case |
| `eventos.de`, `eventos.a` | `from_value`, `to_value` | `from` and `to` are SQL keywords |
| `migraciones` (the applied-migrations table) | `migrations` (`n, name, sum, at`) | renamed by the migration runner when it finds 0.3's |
| migration files | unchanged names (`0001_base.sql`…), folders `migrations/operations` and `migrations/series` | published migrations are never rewritten; new: `operations/0007_english.sql`, `series/0004_english.sql` |
| copies before a migration | `<db>.before-NNNN-<time>` (0.3's `.antes-…` still count and age out) | |

### Host secrets (`/opt/tonatiuh/secrets`, mounted at `/run/secrets`)

| Spanish | English |
|---|---|
| `secretos/{nucleo,recolector,ejecutor}` | `secrets/{core,collector,executor}` |
| `llave-recolector`, `llave-ejecutor`, `llave-nucleo` | `collector-key`, `executor-key`, `core-key` |
| `recolector.env`, `ejecutor.env` | `collector.env`, `executor.env` |
| `protegidos.json` | `protected.json` |
| `go2rtc/camaras.yaml` | `go2rtc/cameras.yaml` |
| `ewc_usuario`, `ewc_intocables.json` | `ewc_user`, `ewc_untouchables.json` |
| `SW_<CLAVE>_USUARIO` (other switches) | `SW_<KEY>_USER` |

### Backend, other

| Spanish | English |
|---|---|
| `backend/generar.sh` (`--comprobar`) | `backend/generate.sh` (`--check`) |
| `backend/verde.sh` | `backend/green.sh` |
| `internal/api/generador.yaml` | `internal/api/generator.yaml` |
| embedded copies `conectores.yaml`, `etiquetas.yaml`, `plantillas.yaml`, `guias.json`/`guias.en.json` | `connectors.yaml`, `labels.yaml`, `templates.yaml`, `guides.json` (English) / `guides.es.json` |
| — | new packages `internal/compat` (reads what 0.3 wrote) and `internal/upgrade` (the 0.3 → 0.4 update of the host root) |
| — | new flag `core -upgrade <root>`: what `tonatiuh update` calls, services stopped, after its own backup |
| export file `formato: 1` | `format: 2`; import still takes format 1 until 1.0 |
| `Go file names` | translated like their package (`camaras13_test.go` → `cameras13_test.go`) |

### Corrections to rows above

| Area | Spanish | Was | Now |
|---|---|---|---|
| text keys | `accion.fallo.no_sabe`, `accion.fallo.desconocido` | both `action.failed.unknown` | `action.failed.outcome_unknown`, `action.failed.state_unknown` |
| SQLite tables | `aparatos` | `devices` (collided with `equipos`) | `user_devices` |
| api JSON fields | `puntos` | `colon` | `points` |
| api JSON fields | `entrada` (stairs) | `in` | `entrance` |
| api JSON fields | `y` (coordinate) | `and` | `y` |
| api JSON fields | `tema` | `topic` | `theme` (screen) / `topic` (agent) |
| api schema names | `Serie` | `Serial` | `Series` |
| text data names | `esta` | `is` | `current` |
| text data types | `numero` | — | `number` |
| events | resume object `todo` | — | `all` |
| Go packages | `modulos/tplink/tplinkfalso` | — | `modules/tplink/faketplink` |
