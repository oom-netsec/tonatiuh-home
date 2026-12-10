# Agents: how a PC tells Tonatiuh how it's doing

*Español: [es/agentes.md](es/agentes.md)*

An **agent** is a small program that runs on a PC or server at home and publishes, every minute, how that machine is doing: CPU, RAM, disks, services and patches. Tonatiuh shows it on the device's page and warns when something goes down.

Tonatiuh doesn't ship an official agent. What it publishes is the **protocol**: anyone can write their own from what's described here. The source of truth is `contract/agents.yaml`; if this page and that file disagree, the file wins.

## What an agent never does

The agent **publishes, and that's all**:

- it doesn't subscribe to any topic;
- it doesn't receive commands or files;
- it doesn't run anything coming from Tonatiuh;
- it doesn't open ports;
- it doesn't publish outside its own topic.

Tonatiuh never connects to the PC. The broker enforces this: each agent's user can only write to its own topic (ACL).

## Registering it

1. In Tonatiuh, on the device's page, register its agent. It asks for the PIN.
2. Tonatiuh shows the username (`agente-` plus 32 hex digits), the password and the topic. The password is shown **only once**: keep it, Tonatiuh stores only its hash. The username and the topic can be seen again on the device's page.
3. **Rotate** issues a new password and the old one stops working. **Revoke** removes the credential. Both ask for the PIN.

A credential belongs to a single device. Tonatiuh accepts up to 24 agents. The username keeps its `agente-` prefix: it is a credential, so it was not renamed in 0.4.

## Reading them: the `agent` connector

Tonatiuh reads agents with its `agent` connector. It needs no settings: since 0.4 it reads the broker the installer sets up (`mosquitto:1883`) on its own. Turn it on and leave it empty; fill in `computer.broker` only if your agents publish to a different broker.

## The connection

| | |
|---|---|
| Protocol | MQTT (3.1.1 or 5) |
| Server | Tonatiuh's IP or name on the home network (for example `tonatiuh.local`) |
| Port | 8883, with TLS |
| Certificate | The agent checks the broker's certificate against Tonatiuh's MQTT CA (`/opt/tonatiuh/mqtt/ca.crt`; see [Getting the CA](#getting-the-ca)). That CA doesn't change when the broker's certificate is renewed |
| Username and password | The ones registration gave you |
| Topic | `tonatiuh/agent/<username>/state` (protocol v2) |
| QoS | 0 |
| Retained | No: an old status isn't replayed when someone reconnects |

### Getting the CA

The broker's CA is `ca.crt` in the installation's `mqtt` folder: `/opt/tonatiuh/mqtt/ca.crt` (or `<DIR>/mqtt/ca.crt` if you installed with `--root DIR`). The folder is readable only by root, so:

1. On the Tonatiuh machine, show it: `sudo cat /opt/tonatiuh/mqtt/ca.crt`.
2. On the PC, save that text, from `-----BEGIN CERTIFICATE-----` to `-----END CERTIFICATE-----` included, as `/etc/tonatiuh-agent/ca.crt` (the path the example below uses).

A certificate is public, so copying it is safe. Never copy `ca.key`, next to it: that is the CA's private key and it never leaves the Tonatiuh machine.

## The message

It's JSON. Everything is optional except `v` and `sent`.

| Field | Type | What it is |
|---|---|---|
| `v` | `2` | Protocol version |
| `sent` | RFC 3339 date and time | The agent's clock. If it's more than 10 min off the server's, the server's is used and that is reported |
| `cpu` | percentage | CPU use |
| `ram` | percentage | Memory use |
| `uptime_h` | hours | Time since boot |
| `disks` | list of `{name, pct, free_gb}` (name, used %, free GB) | Up to 16 disks |
| `services` | list of `{name, active}` (name, running) | Only the ones the owner chose to watch on the device's page; the rest are ignored. Up to 32 |
| `os` | `{name, version}` | The operating system |
| `patches` | `{pending, reviewed}` (pending, last checked) | Pending updates and when they were checked |

Example, on `tonatiuh/agent/agente-0197a000000070008000000000000001/state`:

```json
{"v":2,"sent":"2026-12-02T18:00:00Z","cpu":12.5,"ram":41,"uptime_h":30.2,
 "disks":[{"name":"C:","pct":63,"free_gb":180}],
 "services":[{"name":"sshd","active":true}],
 "os":{"name":"Windows 11 Pro","version":"10.0.26100"},
 "patches":{"pending":2,"reviewed":"2026-12-02T06:00:00Z"}}
```

Each topic carries its own version: a v2 message on the v1 topic, or the other way round, is ignored.

## Agents from before 0.4 (protocol v1)

Agents written for 0.3 and earlier publish protocol v1, with Spanish names, on `tonatiuh/agente/<username>/estado`. Tonatiuh still reads it **until 1.0**, so they keep working; for anything new, use v2 above.

| v1 | v2 |
|---|---|
| `tonatiuh/agente/<username>/estado` | `tonatiuh/agent/<username>/state` |
| `"v":1` | `"v":2` |
| `enviado` | `sent` |
| `encendido_h` | `uptime_h` |
| `discos[{nombre, pct, libre_gb}]` | `disks[{name, pct, free_gb}]` |
| `servicios[{nombre, activo}]` | `services[{name, active}]` |
| `so{nombre, version}` | `os{name, version}` |
| `parches{pendientes, revisado}` | `patches{pending, reviewed}` |

A v1 message, for reference:

```json
{"v":1,"enviado":"2026-12-02T18:00:00Z","cpu":12.5,"ram":41,"encendido_h":30.2,
 "discos":[{"nombre":"C:","pct":63,"libre_gb":180}],
 "servicios":[{"nombre":"sshd","activo":true}],
 "so":{"nombre":"Windows 11 Pro","version":"10.0.26100"},
 "parches":{"pendientes":2,"revisado":"2026-12-02T06:00:00Z"}}
```

## Limits

- **Size:** a message over 16 KB, or one that can't be parsed, is dropped and counted. It changes nothing.
- **Rate:** publishing every 60 s is recommended. Tonatiuh takes at most one every 30 s; the rest are dropped.
- **Silence:** with no news for 10 min, the device shows as off, or down if it wasn't turned off on purpose.
- **What the agent doesn't say isn't known.** A missing field means "unknown", never zero.
- **A watched service that isn't running** puts the device in a warning state.

## A minimal agent

This `sh` agent works on Linux. It publishes RAM and uptime every minute with `mosquitto_pub` (from mosquitto's client package). The addresses are examples.

Keep the username and password in `mosquitto_pub`'s options file, not on the command line, where anyone could see them with `ps`. It goes in `~/.config/mosquitto_pub`, with permissions 600:

```text
-h tonatiuh.local
-p 8883
--cafile /etc/tonatiuh-agent/ca.crt
-u agente-0197a000000070008000000000000001
-P <the password registration gave you>
```

And the agent, `/usr/local/bin/tonatiuh-agent`:

```sh
#!/bin/sh
# Minimal Tonatiuh agent: it publishes, and that's all. Usage: tonatiuh-agent <username>
set -eu
user=$1
while :; do
	ram=$(awk '/^MemTotal:/ {t=$2} /^MemAvailable:/ {a=$2} END {if (t) printf "%.0f", (t-a)*100/t}' /proc/meminfo)
	hours=$(awk '{printf "%.1f", $1/3600}' /proc/uptime)
	now=$(date -u +%Y-%m-%dT%H:%M:%SZ)
	mosquitto_pub -q 0 -t "tonatiuh/agent/$user/state" \
		-m "{\"v\":2,\"sent\":\"$now\",\"ram\":$ram,\"uptime_h\":$hours}" || true
	sleep 60
done
```

What to watch for when writing your own:

- **Measure and publish; don't listen.** If your MQTT library subscribes to something by default, turn it off.
- **Verify the certificate** with `ca.crt`. Never disable TLS verification.
- **Don't send what you don't know.** If you couldn't read the disks, leave `disks` out; don't send `0`.
- **If you can't connect, wait and retry.** Don't keep a queue of old messages: retain is off and an old status is useless.

## The flat format

Some PCs already publish a flat JSON on their own topic; the `pc` connector reads those, not the `agent` one. That format is still read:

```json
{"cpu": 7, "ram": 20, "disk_c": 63, "disk_e": 10, "uptime_h": 30.2, "sshd": true}
```

The names from before 0.4 (`disco_c`, `disco_e`, `encendido_h`) are read too. For a new agent, use the protocol above.
