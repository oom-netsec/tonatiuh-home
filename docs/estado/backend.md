# Backend: estado 0.1

## Hecho (Task 2 y Task 3)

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

## Pendiente

Nada.

## No se hará en 0.1

- El subcomando `recolector -wsd` se queda, aunque desde 0.1 WS-Discovery lo hace el descubridor. Por qué: no estorba, tiene su prueba, y quitarlo sin que Release confirme que ninguna pieza lo llama podría romper una instalación. Se quita en 0.2.
- Un agente de referencia: 0.1 publica el protocolo y un ejemplo mínimo (`docs/agentes.md`). Por qué: lo decidió el arquitecto (diseño, §12 bis); el agente de referencia queda para después de la 1.0.

- `velocidad` no cambia de estado en caliente. Sin su bloque, se arma salvo que el primer arranque haya dicho que no, y solo mide cuando el primer arranque dijo que sí (antes no sale a internet). Se relee en cada vuelta: decir que sí no pide reiniciar. Si se dice que no con el recolector corriendo, deja de medir, pero el conector sigue «corre» hasta el siguiente arranque, y entonces sale «apagado». Por qué: los conectores se arman una sola vez al arrancar, y rearmar uno en caliente es otra pieza del motor del recolector; el caso pasa una sola vez y no mide de más. Queda anotado en el código como `shortcut:`.
