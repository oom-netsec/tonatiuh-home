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

## Pendiente

- El subcomando `recolector -wsd` ya no hace falta (lo hace el descubridor); se puede quitar cuando Release deje de usarlo.

## No se hará en 0.1

- `velocidad` no se apaga ni se vuelve a encender en caliente: si el asistente dice que no con el recolector corriendo, deja de medir, pero el conector sigue «corre» hasta que el recolector vuelva a arrancar (y entonces sale «apagado»). Por qué: los conectores se arman una sola vez al arrancar; rearmar uno en caliente es otra pieza del motor del recolector, y el caso solo pasa una vez, en el primer arranque, sin medir de más. Queda anotado en el código como `shortcut:`.
