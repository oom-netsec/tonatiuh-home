# Backend

One Go module, four binaries. Before using `go`: `source ../release/entorno.sh`.

| Binary | One job | Secrets it sees |
|---|---|---|
| `core` | API, sessions, inventory, history, audit log, SSE. The only one that writes the databases | socket keys, no device credentials |
| `collector` | Reads devices; one module per source, isolated | read-only; camera passwords |
| `executor` | Changes the switch: closed list, PIN, read-back | limited SNMPv3 write, the PIN's hash |
| `discovery` | Listens for WS-Discovery on the LAN and answers the collector | none |

```
browser ─TLS─▶ Caddy ─▶ core ◀─ batches ── collector      (Unix sockets, HMAC-signed requests)
                          └──── orders ─▶ executor ─SNMPv3─▶ switch
```

| Folder | What it is |
|---|---|
| `internal/api` | Generated from `contract/openapi.yaml` (`./generate.sh`; `--check` in CI) |
| `internal/server` | The gateway (Host, origin, limit, session, role, PIN, shape: all taken from the contract) and the handlers |
| `internal/{sessions,auditlog,inventory,series,backups,reports,wifi,live,events,actions}` | One domain each |
| `internal/{collector,modules}` | The reading engine and its modules |
| `internal/executor` | Actions, PIN, protected ports, one-shot TFTP |
| `internal/{db,migrations,signing,logging,fault,bootstrap,snmp,mqtt,syslogd}` | Foundations |
| `internal/compat`, `internal/upgrade` | Reading what 0.3 wrote in Spanish; the 0.3 → 0.4 update of an installed root |

## Testing

```bash
go test -race ./...
```

`internal/integration` builds and starts the binaries against simulated devices (1 min). `./green.sh` runs everything CI runs, offline.

## Configuring

JSON with no extra fields (a typo stops the start). Keys and secrets in 600 files. The examples use documentation addresses.

`core.json`
```json
{"listen": "127.0.0.1:8080", "hosts": ["tonatiuh.local", "192.0.2.61"], "trustedProxies": ["127.0.0.1/32"], "timezone": "Etc/GMT+6",
 "data": "/data", "syslog": "/var/log/net", "oui": "/usr/share/ieee-data/oui.txt", "anchor": "/anchor/auditlog.json", "internal": "/run/tonatiuh/core.sock",
 "collector": {"socket": "/run/tonatiuh/collector.sock", "key": "/secrets/collector-key"},
 "executor": {"socket": "/run/tonatiuh/executor.sock", "key": "/secrets/executor-key"}}
```
`notices` (optional; if missing, `/notices`): a read-only folder with `archives.json`, `filter.json` and `mqtt.json`, what Release leaves for
Health. Also `available.json`, the version that `deploy` left ready on the laptop (Settings → About); if it is missing or malformed, there is no
`available`.

Importing keeps what was there before each import in `data/imports/before-<moment>.json` (600; the last 10 stay). Importing one of them puts
things back as they were. Exports are format 2 (English names); format 1 files (0.3) are still imported until 1.0.

`agents` (optional): `{"folder": "/agents"}`, read and write (on the host, 700 and owned by the core's user). There the core leaves
`agents.json`, `{"changed": "<RFC3339>", "agents": [{"user": "agente-<hex>", "hash": "$7$10000$<salt>$<hash>"}]}` (PBKDF2-SHA512, mosquitto's
format), written whole (temporary file and `rename`); never the password, which is shown only once when enrolling or rotating. From it the host
rebuilds the broker's passwd and ACL: each `agente-*` user writes only on `tonatiuh/agent/<user>/state` (protocol v2) and, until 1.0, on
`tonatiuh/agente/<user>/estado` (v1, agents installed before 0.4), and only comes in through 8883 (TLS with a certificate from the house CA).
Enrolling only reloads the broker (SIGHUP), without cutting anyone off. **Rotating or revoking restarts the broker: it cuts everything on MQTT for a
few seconds** (a PC on MQTT, the 3D printer, the agents), because a connected user stays in until it restarts. The collector stops taking a revoked
agent's messages at once, without waiting for the broker. The host acknowledges in `applied.json` (`{"changed": "<agents.json's>", "applied":
"<RFC3339>"}`, only it writes it): until its `changed` is the last one written, the credential is «pending in the broker». Retiring or deleting a
device revokes its agent. Without the folder, enrolling answers 503. The collector reads the agents with the `computer` block (same broker and
`MQTT_*`); the ACL opens `tonatiuh/agent/#` and `tonatiuh/agente/#` only to the `collector` user, which the installation creates: `MQTT_USER`
must be that one.

`collector.json` (a missing block turns its module off)
```json
{"socket": "/run/tonatiuh/collector.sock", "key": "/secrets/collector-key", "core": "/run/tonatiuh/core.sock", "secrets": "/secrets/collector.env",
 "shadow": true, "store": "/store/cameras", "switch": {"host": "192.0.2.2"}, "ewc": {"url": "https://192.0.2.3/restconf/data/", "fingerprint": "SHA-256 of the certificate"},
 "modem": "192.0.2.1", "probes": true, "internet": true, "speed": {"url": "https://speed.cloudflare.com"}, "upnp": {"description": "http://192.0.2.1:52869/gatedesc.xml"},
 "computer": {"broker": "127.0.0.1:1883", "topic": "pc/state", "mac": "00:00:5e:00:53:69"},
 "printer": {"ip": "192.0.2.76", "url": "http://192.0.2.76:631/ipp/print"}, "github": {"url": "https://api.github.com", "repos": ["org/repo"]},
 "pi": {"root": "/host", "disk": "/host"}, "go2rtc": "unix:/run/video/go2rtc.sock", "cameraSources": {"<device id>": "rtsp://127.0.0.1:8554/tapo_living"}, "bambu": {"server": "us.mqtt.bambulab.com:8883"}, "syslog": {"listen": ":514", "folder": "/var/log/net"}}
```
`upnp.description` (optional): the modem's address; if it is missing or fails, SSDP is asked, which does not answer behind a NAT. It is only
followed if it belongs to `modem`, over `http` and on a private network.

`collector.env`: `SW_USER SW_AUTH SW_PRIV EWC_USER EWC_PASSWORD MQTT_USER MQTT_PASSWORD GITHUB_TOKEN`; with `bambu`, also `BAMBU_UID` (digits
only), `BAMBU_SERIAL` and `BAMBU_TOKEN`. The cloud's `client_id` is created on its own in `store/bambu-client` (in the executor, next to the
journal). With `bambu` and without those secrets the service does not start.

`pi`: besides `/proc` and `/sys` under `root`, it reads `voltage/voltage.json` if it exists (undervoltage and throttling since boot, as the server
says).

`executor.json`
```json
{"socket": "/run/tonatiuh/executor.sock", "key": "/secrets/executor-key", "secrets": "/secrets/executor.env", "pin": "/secrets/pin.env",
 "protected": "/etc/tonatiuh/protected.json", "journal": "/data/actions.jsonl", "switch": "192.0.2.2", "tftp": "0.0.0.0:69",
 "lan": ["192.0.2.0/24"], "vpn": ["198.51.100.0/24"]}
```
`TFTP_PUBLISHED=yes` (the executor's environment variable): the house's port 69 reaches this receiver. It is only needed if `tftp` is not 69;
without it the switch is not asked for its configuration and Health says so.

`executor.env`: `SW_RW_USER SW_RW_AUTH SW_RW_PRIV`. `pin.env` is unchanged. Optional, for the 3D printer's light: `"bambu": {"server":
"us.mqtt.bambulab.com:8883"}` and the same `BAMBU_*` in `executor.env`.

First time: `core -import inventario.yaml -home casa.yaml -protected protected.json`, `core -import-history previous.db` and
`core -import-ha-history home-assistant_v2.db` (copies, optional; if they are cut short, they are repeated), `core -create-admin <user>` (asks
for the password), `executor -new-pin <path>` if there is no PIN.

Updating an install from 0.3.x: `core -upgrade <root>` (with the services stopped, after `tonatiuh update`'s own backup) renames the host
folders and files, and rewrites the configuration, settings, secrets' names, the store and the journal to 0.4's English names, all or
nothing. The databases are migrated when the core opens them (operations 0007, series 0004), each with a copy first.

For the containers: the executor needs `CAP_NET_BIND_SERVICE` (port 69, only while copying); the collector, `net.ipv4.ping_group_range` with its
group for unprivileged pings, and the real IP of whoever sends syslog (host network, or forwarding that keeps it). The three share only
`/run/tonatiuh`.

Audit log: every line is anchored in a separate file (`anchor`) when it is committed. After **restoring an archive** (it brings an anchor older
than its database): `core -reanchor "reason"`, which only accepts a whole chain that contains what was anchored. On another machine:
`core -verify-exported auditlog.ndjson -seen tip.json` with what «export» gives; it remembers the last tip seen and reveals cuts. Entries written
by 0.3 keep their Spanish «what» on disk (the chain covers it); the API reads them in English.

Clock: freshly installed, off for more than 48 h or after a jump in the time, nothing is pruned until it is seen moving forward for a day
(`clock.json` in `data` and in `store`). It resolves itself; restarting does not bring it back, a gap of more than 8 h does.

The edge asks about every video at `GET /internal/video` (Caddy `forward_auth`, with `X-Forwarded-Uri` and the cookie); the `/internal` route is not
published.
