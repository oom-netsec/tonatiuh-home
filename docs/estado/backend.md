# Backend: estado 0.2


## 0.3 (in English from here on)

- Full audit 0.3 (`diseno/auditoria-completa-0.3.md`), backend part, each with its test:
  - E1: a truncated mDNS record drops the packet (it used to loop forever); at most 64 records per packet.
  - E4: mDNS only names the sender's own address.
  - D1: the port rules S13–S20 recognize every IOS interface name (Fast, Gigabit, 2.5/5/10/25/40/100 G, Ethernet; stacked and abbreviated); with an unrecognized one, «no se sabe», never «cumple».
  - E2: secrets, their key, `conectores.json`, floor backgrounds, `ajustes.json`, the Bambu client id and the MQTT keys are written all or nothing (`internal/atomico`: temporary file, fsync, rename only if the write went well, fsync of the folder).
  - E3: a CDP «switch» only protects a port configured as a trunk; the neighbor's name arrives cleaned.
  - D2: the encrypted copy prepares its plain-text files in a private folder (`datos/copia-en-preparacion`), and every run removes what a dead run left.
  - D3: after a while with the clock ahead, readings are saved again (a new segment) and the hourly summary resumes.
  - D4: `base.Tx` rolls back on a panic: the write connection is never kept.
  - D5: the encrypted copy also carries `respaldos/` and `fondos/`.
  - N1: an import file is measured before decoding it (5000 items per list or object, 300 000 values, depth 64): `error.importar.demasiados`.
  - N2: what a device said goes after a marker in the bitácora; the wall and the reader get only the clean part (entries from before 0.3 of failed actions: a generic text).
  - N3: `/ajustes/conectores` hides the error from the reader, like `/ajustes/fuentes`.
  - Low: no Basic over `rtsps` either (the certificate is not verified); neighbor SSIDs cleaned; import uses the API's floor id rule; rotating an agent's credential marks it pending.
- English is the canonical language (phase 1): every language default is `en` (first-run settings, new accounts and wall keys, plans and guides without `idioma`); `contrato/textos/en.yaml` is the reference for the text tests, checked both ways against `es.yaml`. Renaming code, API and contract to English is phase 2 (0.4).


### Audit 0.3, low (all fixed in 0.3, by the owner's decision)

- `anunciar` only looks at questions for its name, caches its address a minute and answers at most once a second (RFC 6762 §6).
- Syslog counts what it doesn't store (from devices that aren't emitters, debug, over the limit) and says it on its source (`fuente.syslog.descartados`); TFTP counts and logs the packets it ignores. What can't be fixed: plain UDP syslog and TFTP can't prove who sent a packet. That's why syslog only stores inventory emitters and TFTP only takes the switch's address, the transfer's own port and a random one-time file name; proving the sender would take syslog over TLS (RFC 5425) and a copy over SCP, which the supported switches don't do with this setup.
- Sondas past their limit deliver what was measured, with an error that says how many weren't; none measured is an error, not «nothing to measure».
- `Vaciar` retries a failed batch one write at a time: what can never be written is dropped and counted (`Imposibles`), the rest is saved.
- `revisiones` are pruned with the same clock guard as the history: older than 6 months, beyond the last 20 of each object, whole groups only; how many is kept (`revisiones_podadas`, migration 0006) so a device that comes back keeps counting.
- `vistos` at 2048 MACs lets the oldest one that isn't an inventory device go, like the switch's edge MACs, and Salud is told.
- A computer that hasn't published in a day leaves the live maps.
- The encrypted copy: days configurable (`copias.dias`), asked for at any time with a `pedir` file next to the copies, checked every minute, and its pruning passes the clock guard.
- First run: 5 wrong codes lock that origin for 15 min; everyone waits only past 100 wrong codes in 15 min (31⁸ codes).

## Hecho (0.2)

- Contrato 0.2 (`contrato/README.md`, «## 0.2»).
- Pared:
  - pisos desde cero (crear, editar, quitar, hasta 8) e importar la geometría; migración `operacion/0005_pared.sql` (medidas y fondo de cada piso);
  - fondo PNG, JPEG o SVG hasta 2 MB, reconocido por su contenido y guardado saneado (`internal/fondo`): PNG y JPEG se recodifican (sin metadatos); de un SVG queda solo dibujo y texto (sin scripts, manejadores, `foreignObject`, imágenes, enlaces ni entidades);
  - se sirve con `Content-Security-Policy: sandbox; default-src 'none'; style-src 'unsafe-inline'` y `X-Content-Type-Options: nosniff`; el archivo va en `<datos>/fondos/<piso>` (0600).
  - La puerta acepta `application/octet-stream` solo en la operación que lo declara (el fondo), con su propio tope.
- Agregar aparato (lectura):
  - `GET /conectores/tipos` sale de `conectores.yaml`, sin los campos de la instalación;
  - el núcleo escribe los bloques en `ajustes/conectores.json` (0640, sin secretos); los secretos van al recolector, que los guarda cifrados (AES-256-GCM) en su almacén, con la llave en otro archivo del almacén;
  - por secreto: si no viene se queda, `null` lo quita (también uno del archivo de secretos de antes) y un texto lo reemplaza;
  - quitar un bloque quita sus secretos, salvo los que usa otro conector que sigue con bloque (MQTT de `pc` y `agente`);
  - la bitácora dice qué campos y qué secretos cambiaron, nunca sus valores;
  - probar: una lectura en el recolector con el bloque propuesto, 30 s de tope, una a la vez, sin guardar nada.
- Rearme en caliente: el recolector relee cada 2 s los bloques, sus secretos y lo contestado sobre velocidad, y rearma solo el conector cuya configuración cambió (`Motor.Armar`). `GET /ajustes/conectores` trae `rearme`. Esto cierra el atajo de velocidad: decir que no la apaga sin reiniciar.
- Migración única: la primera vez que hace falta (al arrancar el núcleo, o antes de escribir un bloque) los bloques de lectura de `recolector.json` pasan a `ajustes/conectores.json`, con quien «migración» y un asiento en la bitácora. Desde entonces el recolector ignora esos campos de `recolector.json`; el archivo de secretos de antes sigue valiendo debajo de los guardados.
- Red de la casa en una instalación nueva: sin prefijo importado, es la subred de la ruta por defecto que reporta el descubridor (`DatosObservados.red`); un prefijo importado sigue mandando. Antes, sin importar, descubrir cámaras salía vacío y probar rechazaba toda IP.
- De 0.1 a 0.2: si `ajustes.json` está en datos y no en su carpeta, el núcleo lo copia (0640), lo anota en la bitácora y deja el viejo.
- `wsd.json` en 0640: el recolector lo lee por grupo (en v0.1.0 salía en 0600 y descubrir no veía nada).
- Sondas en una instalación nueva: sin equipos que vigilar mide la puerta de enlace de la ruta por defecto (la reporta el descubridor, como la subred) y su fuente lleva la nota `fuente.sondas.puerta`; sin puerta, entrega una lectura vacía y la nota es `fuente.sondas.nada`. Está ok, nunca «no se sabe». Con equipos en el inventario, como siempre.
- La puerta de enlace caída se ve: métricas `net.puerta.latencia` y `net.puerta.perdida`, y en la portada cuenta como un equipo caído (estado caido, un problema, marca de cambio «resumen»). No sale por el evento `estado`, que es de equipos del inventario (uuid).
- Auditoría de cierre 0.2:
  - Probar no lleva las contraseñas guardadas a otro destino: con otro host, url, dirección o lista, los secretos obligatorios van en el cuerpo (400 `error.conector.otro_destino`) y los demás guardados se mandan nulos.
  - Fondo: tope de 16 Mpx y de 64 MB decodificados (ancho × alto × bytes por pixel), medidos con `DecodeConfig` antes de decodificar; una prueba por defensa del saneado y los mutantes de la auditoría mueren (también el nonce de GCM, el filtro de caracteres de control y el tope de 64 entradas).
  - La migración guarda lo que no pasa la validación marcado como descartado: en la bitácora, y su rearme dice fallo; el recolector no lo arma.
  - Un pánico al armar se queda en su conector (también en probar). Una prueba cuya lectura no respeta el tope sigue contando: mientras viva, no se lanza otra.
  - Poner o quitar un bloque escribe primero `conectores.json`; si el recolector no toma los secretos, vuelve el archivo de antes.
- Fuera `recolector -wsd` (y `-lan`, `-puerto`): WS-Discovery lo hace el descubridor desde 0.1.
- La copia cifrada lleva también `conectores.json`; `tonatiuh respaldar` ya llevaba el almacén entero (los secretos y su llave) y la carpeta de ajustes.
- `fuentesCamaras` vale en el bloque de cualquier conector de cámaras que la pida (`tapo` o `dahua`): el módulo es uno y se arma con todas.
- Exportar lleva `anchoCm` y `fondoCm` de cada piso y nunca su fondo; importar conserva el fondo del piso que ya existe y, si el archivo no trae medidas, las suyas.

## Hecho en 0.1 (Task 2 y Task 3)

- Contrato 0.1 (`contrato/README.md`, «## 0.1»).
- Fuera: GitHub (conector, módulo, lectura, ruta) y las pruebas que comparaban con la app anterior (`internal/paridad`, `legado/`).
- `pi` pasa a `host` (`internal/modulos/casa/host.go`): cualquier Linux; voltaje y freno solo en una Raspberry Pi (`get_throttled`). Métricas `host.temperatura` y `host.bajo_voltaje`.
- Primer arranque (`internal/primer`): código de un uso en `<datos>/primer-arranque.txt` (0600), su hash en `primer-arranque.json`, ficha de 30 min, tope de 5 fallos y 15 min, vence a las 24 h. El PIN lo fija el ejecutor (`POST /pin/fijar` por su socket). Lo contestado queda en `<datos>/ajustes.json`.
- «En tu red» (`GET /red/observados`) y «Aprobar todos» (`POST /equipos/por-aprobar/todos`).
- Encendidos de fábrica en el recolector: `sondas`, `internet` y `host` sin bloque (con `false` se apagan); `velocidad` según `ajustes.json`.
- Tareas del host dentro de los contenedores:
  - certificado del MQTT de los agentes (`internal/mantenimiento`, se renueva 30 días antes);
  - copia cifrada con age los días 1 y 15, seis meses (`internal/mantenimiento`);
  - `agentes.passwd` y `agentes.acl` para mosquitto (`internal/agentes`);
  - rotación del syslog: 183 días y `syslog.topeMb` configurable.
- Zona horaria: `zona` vacía toma `TZ`; sin `TZ`, UTC.
- Sin puertos fijos de la casa en el ejecutor ni en el importador: todo sale de `protegidos.json`.
- `backend/verde.sh`: contrato, generadores, `go vet`, `go test` y guardián.

## Hecho (Task 4)

- `internal/descubre`: subred de la ruta por defecto (tope 1024, sin redes de contenedores), ARP, nombres por mDNS, SSDP y la respuesta a `tonatiuh.local`.
- `cmd/descubridor`: una vuelta por minuto (barrido, mDNS, SSDP, ARP); entrega por `GET /observados` en su socket (0660); WS-Discovery cada 5 min o cuando el recolector deja «pedir» en la carpeta compartida; anuncia `tonatiuh.local` si así se configura.
- Conector `descubrimiento` (de fábrica): fuente `observados`; lo visto entra «en la red» a por aprobar y a «En tu red»; el nombre que dijo el aparato es el sugerido.

## Hecho (Task 7, parte técnica de la documentación)

- `docs/conectores.md` y `docs/en/connectors.md`: cómo agregar un conector, con `ipp` como ejemplo.
- `docs/agentes.md` y `docs/en/agents.md`: el protocolo de los agentes y un agente mínimo.
- `contrato/agentes.yaml` sin referencias a la casa.
- Después de la revisión: la CA de la puerta se pide por URL, las llaves y archivos que lee mosquitto van en 0640, y `ajustes.json` vive en su propia carpeta.

## Hecho (de fábrica, sin aparatos)

- El ejecutor arranca sano sin switch, EWC, Bambu ni TFTP: obligatorios solo `socket` y `diario` (más la `llave` del socket, que pone el instalador). Sin `pin`, el archivo va junto al diario. Un switch o un Bambu a medias se dice en el log y no detiene el arranque. Cada escritura sin su bloque responde `no_configurado`; `POST /pin/fijar` funciona siempre.
- El recolector arranca sin archivo de secretos; el núcleo, con solo lo de la instalación.

## Hecho (auditoría de cierre)

- Primer arranque: el código se gasta con el primer canje bueno (vuelve a servir si su ficha vence sin terminar), `Terminar` va bajo candado de principio a fin, y el PIN se fija al final: reintentar con la misma ficha termina bien, sin repetir la cuenta ni el PIN. El código se sortea uniforme sobre las 31 letras y cifras sin ambiguos.
- La copia cifrada prepara sus archivos junto a las copias, no en `/tmp` (en el contenedor es un tmpfs de 64 MB).
- `GET /red/observados` ya no lo ve la pared: trae las IP y MAC de toda la red.
- `descubre`: ignora las interfaces de VPN (`wg*`, `tun*`, `tap*`, `tailscale*`, `zt*`), toma la ruta por defecto de menor métrica, y al recortar a /22 solo salta la red y la difusión reales.
- Reanudar: si el núcleo arranca con admin y el ejecutor sin PIN, el asistente vuelve con un código nuevo y solo fija el PIN; el cierre del asistente cambia en memoria solo si quedó guardado.
- Decisión: `POST /equipos/por-aprobar/todos` sigue sin PIN. Aprobar no escribe en ningún aparato, queda en la bitácora y se deshace quitando el equipo del inventario; el PIN es para lo que cambia la red.

- Se cambió un comentario de la migración `series/0001_base.sql` (nombraba un cuarto de la casa). Su suma la calcula el núcleo del archivo al arrancar: no hay nada que actualizar, y en 0.1 no existe ninguna base instalada. Desde la 0.1, las migraciones publicadas no se reescriben: un cambio va en una migración nueva.

## Pendiente

Nada.

## No se hará en 0.1

- La zona `Etc/GMT+6` de las pruebas se queda. Por qué: es un desfase genérico (−06:00, el de buena parte de América Central y del Norte), no una ciudad; cambiarla obliga a recalcular a mano unas 25 pruebas de programadas, permisos y agenda que fijan horas en UTC, con riesgo de romper lo que cuidan (el horario de verano y los saltos de reloj) a cambio de una pista muy débil.

- Un agente de referencia: 0.1 publica el protocolo y un ejemplo mínimo (`docs/agentes.md`). Por qué: lo decidió el arquitecto (diseño, §12 bis); el agente de referencia queda para después de la 1.0.

## Atajos de 0.2 (anotados como `shortcut:` en el código)

- Probar adivina el conteo y la versión de cada fuente (la lista más larga; `version` o `firmware`).
- Probar mide `lecturaKb` después de leer: los módulos entregan valores, no bytes. El tope de memoria de la lectura lo pone cada módulo (los de HTTP leen con `LimitReader`; SNMP y MQTT, por paquete).

## No se hará en 0.2

- La llave de los secretos guardados se queda junto a ellos, en otro archivo del almacén (0600). Protege una copia del almacén sin la llave, no a quien lee el disco entero. Por qué: lo decidió el arquitecto; sacarla a un TPM o a systemd-creds depende del equipo y de la instalación, y `tonatiuh respaldar` necesita llevar las dos para que restaurar funcione. Está en el manual de instalación.
