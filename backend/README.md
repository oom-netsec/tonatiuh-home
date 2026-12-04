# Backend

Un módulo Go, tres binarios. Antes de usar `go`: `source ../release/entorno.sh`.

| Binario | Una tarea | Secretos que ve |
|---|---|---|
| `nucleo` | API, sesiones, inventario, historial, bitácora, SSE. Único que escribe las bases | llaves de socket, ninguna credencial de equipos |
| `recolector` | Leer equipos; un módulo por fuente, aislado | solo lectura; contraseñas de cámaras |
| `ejecutor` | Cambiar el switch: lista cerrada, PIN, relectura | escritura SNMPv3 limitada, hash del PIN |

```
navegador ─TLS─▶ Caddy ─▶ nucleo ◀─ lotes ── recolector      (sockets Unix, peticiones firmadas con HMAC)
                             └──── órdenes ─▶ ejecutor ─SNMPv3─▶ switch
```

| Carpeta | Qué es |
|---|---|
| `internal/api` | Generado de `contrato/openapi.yaml` (`./generar.sh`; `--comprobar` en CI) |
| `internal/servidor` | La puerta (Host, origen, límite, sesión, rol, PIN, forma: todo sacado del contrato) y los manejadores |
| `internal/{sesiones,bitacora,inventario,series,respaldos,informes,wifi,vivo,eventos,acciones}` | Un dominio cada uno |
| `internal/{recolector,modulos}` | Motor de lectura y sus módulos |
| `internal/ejecutor` | Acciones, PIN, protegidos, TFTP de un uso |
| `internal/{base,migraciones,firma,registro,fallo,arranque,snmp,mqtt,syslogred}` | Cimientos |
| `internal/paridad` | Corre la app anterior (Python) sobre los mismos datos y compara, en las pruebas |

## Probar

```bash
go test -race ./...
```

`internal/integracion` compila y arranca los tres binarios contra equipos simulados (1 min).

## Configurar

JSON sin campos de más (un error de dedo detiene el arranque). Llaves y secretos en archivos 600. Los ejemplos usan direcciones de documentación.

`nucleo.json`
```json
{"escucha": "127.0.0.1:8080", "hosts": ["tonatiuh.local", "192.0.2.61"], "puertas": ["127.0.0.1/32"], "zona": "Etc/GMT+6",
 "datos": "/datos", "syslog": "/var/log/red", "oui": "/usr/share/ieee-data/oui.txt", "ancla": "/ancla/bitacora.json", "interno": "/run/tonatiuh/nucleo.sock",
 "recolector": {"socket": "/run/tonatiuh/recolector.sock", "llave": "/secretos/llave-recolector"},
 "ejecutor": {"socket": "/run/tonatiuh/ejecutor.sock", "llave": "/secretos/llave-ejecutor"}}
```
`avisos` (opcional; si falta, `/avisos`): carpeta de solo lectura con `copias.json`, `filtro.json` y `mqtt.json`, lo que release deja dicho para Salud. Desde 1.15 también `disponible.json`, la versión que `desplegar.sh` dejó lista en la laptop (Ajustes → Acerca); si falta o no tiene la forma, no hay `disponible`.

Importar (1.15) guarda lo que había antes de cada importación en `datos/importaciones/antes-<momento>.json` (600; se quedan los 10 últimos). Importar uno de ellos lo deja como estaba.

`agentes` (1.14, opcional): `{"carpeta": "/agentes"}`, de lectura y escritura (en el host, 700 y del usuario del núcleo). Ahí el núcleo deja
`agentes.json`, `{"cambiado": "<RFC3339>", "agentes": [{"usuario": "agente-<12 hex>", "hash": "$7$10000$<sal>$<hash>"}]}` (PBKDF2-SHA512, el formato de
mosquitto), escrito de golpe (temporal y `rename`); nunca la contraseña, que se ve una sola vez al dar de alta o rotar. El host rehace con él el
passwd y la ACL del broker: cada `agente-*` solo escribe en `tonatiuh/agente/<usuario>/estado` y solo entra por 8883 (TLS con certificado de la CA de
la casa). Una alta solo recarga el broker (SIGHUP), sin cortar a nadie. **Rotar o revocar reinicia el broker: corta unos segundos todo lo de MQTT**
(laptop-1, la impresora 3D, los agentes), porque un usuario conectado sigue dentro hasta que se reinicia. El recolector deja de tomar lo de un
revocado en el acto, sin esperar al broker. El host acusa en
`aplicado.json` (`{"cambiado": "<el de agentes.json>", "aplicado": "<RFC3339>"}`, solo lo escribe él): hasta que su `cambiado` sea el último escrito,
la credencial está «pendiente en el broker». Retirar o borrar un equipo revoca su agente. Sin carpeta, dar de alta contesta 503. El recolector lee a los agentes con el bloque `computadora`
(mismo broker y `MQTT_*`); la ACL solo le abre `tonatiuh/agente/#` al usuario `recolector`, que la instalación deja dado de alta: `MQTT_USUARIO`
tiene que ser ese.

`recolector.json` (un bloque ausente apaga su módulo)
```json
{"socket": "/run/tonatiuh/recolector.sock", "llave": "/secretos/llave-recolector", "nucleo": "/run/tonatiuh/nucleo.sock", "secretos": "/secretos/recolector.env",
 "sombra": true, "almacen": "/almacen/camaras", "switch": {"host": "192.0.2.2"}, "ewc": {"url": "https://192.0.2.3/restconf/data/", "huella": "SHA-256 del certificado"},
 "modem": "192.0.2.1", "sondas": true, "internet": true, "velocidad": {"url": "https://speed.cloudflare.com"}, "upnp": {"descripcion": "http://192.0.2.1:52869/gatedesc.xml"},
 "computadora": {"broker": "127.0.0.1:1883", "tema": "laptop-1/windows/estado", "mac": "00:00:5e:00:53:69"},
 "impresora": {"ip": "192.0.2.76", "url": "http://192.0.2.76:631/ipp/print"}, "github": {"url": "https://api.github.com", "repos": ["org/repo"]},
 "pi": {"raiz": "/host", "disco": "/host"}, "go2rtc": "unix:/run/video/go2rtc.sock", "fuentesCamaras": {"<id del equipo>": "rtsp://127.0.0.1:8554/tapo_sala"}, "bambu": {"servidor": "us.mqtt.bambulab.com:8883"}, "syslog": {"escucha": ":514", "carpeta": "/var/log/red"}}
```
`upnp.descripcion` (opcional): la dirección del módem; si falta o falla se pregunta por SSDP, que detrás de un NAT no contesta. Solo se sigue si es de `modem`, por `http` y en red privada.

`recolector.env`: `SW_USUARIO SW_AUTH SW_PRIV EWC_USUARIO EWC_CONTRASENA MQTT_USUARIO MQTT_CONTRASENA GITHUB_TOKEN`; con `bambu`, además `BAMBU_UID` (solo números), `BAMBU_SERIE` y `BAMBU_TOKEN`. El `client_id` de la nube se crea solo en `almacen/bambu-cliente` (en el ejecutor, junto al diario). Con `bambu` sin esos secretos el servicio no arranca

`pi`: además de `/proc` y `/sys` bajo `raiz`, lee `voltaje/voltaje.json` si existe (bajo voltaje y freno desde el arranque, dicho por la Pi).

`ejecutor.json`
```json
{"socket": "/run/tonatiuh/ejecutor.sock", "llave": "/secretos/llave-ejecutor", "secretos": "/secretos/ejecutor.env", "pin": "/secretos/pin.env",
 "protegidos": "/etc/tonatiuh/protegidos.json", "diario": "/datos/acciones.jsonl", "switch": "192.0.2.2", "tftp": "0.0.0.0:69",
 "lan": ["192.0.2.0/24"], "vpn": ["198.51.100.0/24"]}
```
`TFTP_PUBLICADO=si` (variable de entorno del ejecutor): el puerto 69 de la casa llega a este receptor. Solo hace falta si `tftp` no es el 69; sin ella no se le pide la configuración al switch y Salud lo dice.

`ejecutor.env`: `SW_RW_USUARIO SW_RW_AUTH SW_RW_PRIV`. `pin.env` es el de hoy, sin cambios. Opcional, para la luz de la impresora 3D: `"bambu": {"servidor": "us.mqtt.bambulab.com:8883"}` y los mismos `BAMBU_*` en `ejecutor.env`.

Primera vez: `nucleo -importar inventario.yaml -casa casa.yaml -protegidos protegidos.json`, `nucleo -historial catalyst.db` y `nucleo -historial-ha home-assistant_v2.db` (copias, opcionales; si se cortan, se repiten), `nucleo -crear-admin <usuario>` (pide la contraseña), `ejecutor -nuevo-pin <ruta>` si no hay PIN.

Para los contenedores: el ejecutor necesita `CAP_NET_BIND_SERVICE` (puerto 69, solo mientras copia); el recolector, `net.ipv4.ping_group_range` con su grupo
para los pings sin privilegios, y la IP real de quien manda syslog (red del host o reenvío que la conserve). Los tres comparten solo `/run/tonatiuh`.

Bitácora: cada renglón se ancla en un archivo aparte (`ancla`) al confirmarse. Después de **restaurar una copia** (trae un ancla más vieja que
su base): `nucleo -reanclar "motivo"`, que solo acepta una cadena entera que contenga lo anclado. En otra máquina:
`nucleo -verificar-exportada bitacora.ndjson -visto punta.json` con lo que da «exportar»; recuerda la última punta vista y delata cortes.

Reloj: recién instalada, apagada más de 48 h o tras un salto de la hora no se poda nada hasta verla avanzar un día (`reloj.json` en `datos` y en `almacen`). Se resuelve sola; reiniciar no la regresa, un hueco de más de 8 h sí.

La puerta pregunta por cada video a `GET /interno/video` (Caddy `forward_auth`, con `X-Forwarded-Uri` y la cookie); la ruta `/interno` no se publica.
