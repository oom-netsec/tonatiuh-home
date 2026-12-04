# Agentes: cómo una PC le cuenta a Tonatiuh cómo está

*English: [en/agents.md](en/agents.md)*

Un **agente** es un programa chico que corre en una PC o un servidor de la casa y publica, cada minuto, cómo está ese equipo: CPU, RAM, discos, servicios y parches. Tonatiuh lo muestra en la ficha del equipo y avisa si algo se cae.

Tonatiuh no trae un agente oficial en 0.1. Lo que publica es el **protocolo**: cualquiera puede escribir el suyo con lo que aquí se dice. La fuente de verdad es `contrato/agentes.yaml`; si esta página y ese archivo no coinciden, gana el archivo.

## Lo que un agente nunca hace

El agente **publica y nada más**:

- no se suscribe a ningún tema;
- no recibe órdenes ni archivos;
- no ejecuta nada que venga de Tonatiuh;
- no abre puertos;
- no publica fuera de su tema.

Tonatiuh nunca se conecta a la PC. El broker se encarga de que así sea: el usuario de cada agente solo puede escribir en su propio tema (ACL).

## Darlo de alta

1. En Tonatiuh, en la ficha del equipo, da de alta su agente. Pide el PIN.
2. Tonatiuh enseña **una sola vez** el usuario (`agente-` y 32 cifras hexadecimales), la contraseña y el tema. Guárdalos: Tonatiuh solo guarda el hash de la contraseña.
3. **Rotar** da una contraseña nueva y la anterior deja de servir. **Revocar** quita la credencial. Las dos piden PIN.

Una credencial es de un solo equipo. Tonatiuh admite hasta 24 agentes.

## La conexión

| | |
|---|---|
| Protocolo | MQTT (3.1.1 o 5) |
| Servidor | La IP o el nombre de Tonatiuh en la red de la casa (por ejemplo `tonatiuh.local`) |
| Puerto | 8883, con TLS |
| Certificado | El agente comprueba el del broker con la CA del MQTT de Tonatiuh (`ca.crt`, en la carpeta `mqtt` de la instalación; ver el manual de instalación). Esa CA no cambia cuando se renueva el certificado del broker |
| Usuario y contraseña | Los que dio el alta |
| Tema | `tonatiuh/agente/<usuario>/estado` |
| QoS | 0 |
| Retenido | No: un estado viejo no se repite cuando alguien se reconecta |

## El mensaje

Es JSON. Todo es opcional salvo `v` y `enviado`.

| Campo | Tipo | Qué es |
|---|---|---|
| `v` | `1` | Versión del protocolo |
| `enviado` | fecha y hora RFC 3339 | La hora del agente. Si difiere más de 10 min de la del servidor, se usa la del servidor y se dice |
| `cpu` | porcentaje | Uso de CPU |
| `ram` | porcentaje | Uso de memoria |
| `encendido_h` | horas | Tiempo desde que arrancó |
| `discos` | lista de `{nombre, pct, libre_gb}` | Hasta 16 discos |
| `servicios` | lista de `{nombre, activo}` | Solo los que el dueño puso a vigilar en la ficha del equipo; los demás se ignoran. Hasta 32 |
| `so` | `{nombre, version}` | El sistema operativo |
| `parches` | `{pendientes, revisado}` | Actualizaciones pendientes y cuándo se revisó |

Ejemplo:

```json
{"v":1,"enviado":"2026-12-02T18:00:00Z","cpu":12.5,"ram":41,"encendido_h":30.2,
 "discos":[{"nombre":"C:","pct":63,"libre_gb":180}],
 "servicios":[{"nombre":"sshd","activo":true}],
 "so":{"nombre":"Windows 11 Pro","version":"10.0.26100"},
 "parches":{"pendientes":2,"revisado":"2026-12-02T06:00:00Z"}}
```

## Topes

- **Tamaño:** un mensaje de más de 16 KB, o que no se entiende, se tira y se cuenta. No cambia nada.
- **Ritmo:** conviene publicar cada 60 s. Tonatiuh toma a lo más uno cada 30 s; los demás se tiran.
- **Silencio:** sin noticias en 10 min, el equipo sale apagado, o caído si no se apaga a propósito.
- **Lo que el agente no dice no se sabe.** Un campo ausente es «no se sabe», nunca un cero.
- **Un servicio vigilado inactivo** pone al equipo en aviso.

## Un agente mínimo

Este agente en `sh` sirve para Linux. Publica RAM y tiempo encendido cada minuto con `mosquitto_pub` (del paquete de clientes de mosquitto). Las direcciones son de ejemplo.

Guarda el usuario y la contraseña en el archivo de opciones de `mosquitto_pub`, no en la línea de comandos, donde cualquiera los vería con `ps`. Va en `~/.config/mosquitto_pub`, con permisos 600:

```text
-h tonatiuh.local
-p 8883
--cafile /etc/tonatiuh-agente/ca.crt
-u agente-0197a000000070008000000000000001
-P la-contraseña-que-dio-el-alta
```

Y el agente, `/usr/local/bin/tonatiuh-agente`:

```sh
#!/bin/sh
# Agente mínimo de Tonatiuh: publica y nada más. Uso: tonatiuh-agente <usuario>
set -eu
usuario=$1
while :; do
	ram=$(awk '/^MemTotal:/ {t=$2} /^MemAvailable:/ {a=$2} END {if (t) printf "%.0f", (t-a)*100/t}' /proc/meminfo)
	horas=$(awk '{printf "%.1f", $1/3600}' /proc/uptime)
	ahora=$(date -u +%Y-%m-%dT%H:%M:%SZ)
	mosquitto_pub -q 0 -t "tonatiuh/agente/$usuario/estado" \
		-m "{\"v\":1,\"enviado\":\"$ahora\",\"ram\":$ram,\"encendido_h\":$horas}" || true
	sleep 60
done
```

Lo que conviene cuidar al escribir uno propio:

- **Mide y publica; no escuches.** Si tu biblioteca MQTT se suscribe por defecto a algo, apágalo.
- **Comprueba el certificado** con `ca.crt`. Nunca desactives la verificación de TLS.
- **No mandes lo que no sabes.** Si no pudiste leer los discos, omite `discos`; no mandes `0`.
- **Si no se puede conectar, espera y reintenta.** No guardes una cola de mensajes viejos: el retenido está apagado y un estado viejo no sirve.

## El formato plano

Hay PCs que ya publican un JSON plano en su propio tema; las lee el conector `pc`, no el de agentes. Ese formato también se sigue leyendo:

```json
{"cpu": 7, "ram": 20, "disco_c": 63, "disco_e": 10, "encendido_h": 30.2, "sshd": true}
```

Para un agente nuevo, usa el protocolo de arriba.
