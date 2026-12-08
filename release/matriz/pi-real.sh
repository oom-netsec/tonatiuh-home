#!/bin/bash
# La celda «pi-real»: los mismos 7 pasos de celda.sh en una Raspberry Pi de verdad, recién flasheada y sin motor, más un octavo:
# el voltaje y la temperatura que lee el conector host. El bajo voltaje se anota pero no es rojo (puede faltarle su fuente).
# OJO: la Pi está en una LAN real. Nada de lo que ve entra al repo: el resultado lleva solo verde o rojo, la duración y conteos.
# Los registros se quedan en ~/.cache/tonatiuh-producto/pi-real y se borran al terminar (con CONSERVAR=1 se quedan, para diagnosticar).
# pi-real-lectura (una celda cuyo nombre empieza así): con los equipos de la casa SOLO PARA LEER y sin credenciales. Sin PIN, el
# ejecutor no puede escribir: se comprueba que no tenga PIN ni bloques antes de leer y antes de desinstalar (si los tiene, aborta).
# Lee módem (UPnP), impresora (IPP), cámaras ONVIF (solo WS-Discovery), mDNS/SSDP, sondas e internet; de cada uno, solo conteos.
# Los bloques los pone lectura-descubre.py desde la Pi, por su API: las direcciones de la casa nunca salen de ella. No reinicia (eso es pi-real).
# pi-imagen (una celda cuyo nombre empieza así): la Pi arrancó de la imagen de SD (release/imagen-sd), sin instalar nada a mano. Se
# espera su primer arranque (el código y la huella en /boot/firmware, la unidad deshabilitada y la copia del paquete borrada) y se
# siguen los mismos pasos. Con PREPARAR_IMAGEN=1 no hace falta grabar la tarjeta: en una Pi limpia se ponen el paquete, el guion
# y la unidad tal como quedan en la imagen (habilitada con un enlace), se reinicia y se sigue igual; al final se quitan.
# Uso: PI_SSH=usuario@ip PI_LLAVE=<llave ssh> pi-real.sh <nombre de la celda> <tonatiuh-<versión>.tar.gz>
set -uo pipefail
aqui=$(cd "$(dirname "$0")" && pwd)
celda=${1:?uso: pi-real.sh <celda> <paquete.tar.gz>}; paquete=$(readlink -f "${2:?uso: pi-real.sh <celda> <paquete.tar.gz>}")
: "${PI_SSH:?falta PI_SSH=usuario@ip}" "${PI_LLAVE:?falta PI_LLAVE=<llave>}"
ip=${PI_SSH#*@}
T=$HOME/.cache/tonatiuh-producto/pi-real/$celda; rm -rf "$T"; mkdir -p "$T"; chmod 700 "$T"
v=$(tar -xzOf "$paquete" --wildcards '*/version.txt' | sed -n 's/^version=//p')
commit=$(tar -xzOf "$paquete" --wildcards '*/version.txt' | sed -n 's/^commit=//p' | cut -c1-10)
# both go into orders run on the Pi: only plain values (a package is data, not a script)
[[ $v =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "  ✗ $celda: «$v» no es una versión válida" >&2; exit 1; }
[[ ${paquete##*/} =~ ^[A-Za-z0-9._-]+$ ]] || { echo "  ✗ $celda: el nombre del paquete no es válido" >&2; exit 1; }
t0=$SECONDS paso=0 lectura='' imagen='' total=8
case $celda in pi-real-lectura*) lectura=1 total=10 ;; pi-imagen*) imagen=1 ;; esac
nota=/boot/firmware/tonatiuh-primer-arranque.txt
# lo que la imagen trae además de Raspberry Pi OS (con PREPARAR_IMAGEN=1 lo pone la celda, y al terminar lo quita)
de_la_imagen="/opt/tonatiuh-paquete /usr/local/lib/tonatiuh /etc/systemd/system/tonatiuh-primer-arranque.service /etc/systemd/system/multi-user.target.wants/tonatiuh-primer-arranque.service /etc/systemd/system/tonatiuh-nota.service /etc/systemd/system/tonatiuh-nota.timer /etc/systemd/system/timers.target.wants/tonatiuh-nota.timer $nota"
bien() { paso=$((paso + 1)); printf '%s\t%s\t%s\n' "$paso" "$1" "$2" >>"$T/pasos.tsv"; echo "  ✓ $celda $paso. $1: $2"; }
fin() { # una fila en el resultado (sin nada de la LAN) y, salvo CONSERVAR=1, sin registros
  local res=$1 det=$2 seg=$((SECONDS - t0)) r=${RESULTADO:-$aqui/resultado-pi-real-${v%.*}.md}
  [ -f "$r" ] || printf '# Matriz %s\n\n| Celda | Paquete | Resultado | Duración | Detalle |\n|---|---|---|---|---|\n' "${v%.*}" >"$r"
  grep -v "^| $celda |" "$r" >"$r.n"; mv "$r.n" "$r"
  printf '| %s | %s | %s | %d min %02d s | %s |\n' "$celda" "$commit" "$res" $((seg / 60)) $((seg % 60)) "$det" >>"$r"
  [ "${CONSERVAR:-}" = 1 ] || rm -rf "$T"
}
rojo() { echo "  ✗ $celda: $1"; fin rojo "paso $((paso + 1)): $1"; exit 1; }
# al salir sin verde (roja o un error del guion) después de instalar: se desinstala igual y la Pi queda limpia (CONSERVAR=1: no)
quitar_preparado() { [ "${PREPARAR_IMAGEN:-}" = 1 ] && [ -n "${preparado:-}" ] && "${S[@]}" "sudo systemctl disable --now tonatiuh-nota.timer; sudo rm -rf $de_la_imagen && sudo systemctl daemon-reload" >/dev/null 2>&1; true; }
limpiar() {
  [ -n "${instale:-}" ] && [ -z "${verde:-}" ] && [ "${CONSERVAR:-}" != 1 ] || { [ "${CONSERVAR:-}" = 1 ] || [ -n "${verde:-}" ] || quitar_preparado; return 0; }
  local cli="sh $v/tonatiuh"; [ -z "$imagen" ] || cli=tonatiuh   # la imagen borra su copia del paquete al terminar
  "${S[@]}" "[ ! -f /opt/tonatiuh/instalacion.json ] || { echo 'borrar datos' >/tmp/respuesta && sudo env TONATIUH_TTY=/tmp/respuesta $cli desinstalar --si --borrar-datos; }; rm -f /tmp/respuesta ${paquete##*/}; rm -rf $v" >/dev/null 2>&1 ||
    echo "  ✗ $celda: no se pudo desinstalar al salir: limpia la Pi a mano"
  quitar_preparado
}
trap limpiar EXIT

# the Pi's host key is kept between runs (accept-new: the first time; a changed key stops the cell). A re-flashed Pi has a new key:
# PI_LLAVE_NUEVA=1 forgets the old one, on purpose. Hashed (HashKnownHosts): the file does not say the Pi's address
K=$HOME/.cache/tonatiuh-producto/pi-real-known_hosts; touch "$K"; chmod 600 "$K"
[ "${PI_LLAVE_NUEVA:-}" != 1 ] || ssh-keygen -q -R "$ip" -f "$K" >/dev/null 2>&1
S=(ssh -q -i "$PI_LLAVE" -o IdentitiesOnly=yes -o StrictHostKeyChecking=accept-new -o HashKnownHosts=yes -o UserKnownHostsFile="$K" -o ConnectTimeout=10 -o BatchMode=yes "$PI_SSH")
esperar() { local hasta=$((SECONDS + $1)); shift; until "$@" >/dev/null 2>&1; do [ $SECONDS -lt $hasta ] || return 1; sleep 5; done; }
web() { curl -sk --max-time 20 --resolve "tonatiuh.local:443:$ip" -H "Host: tonatiuh.local" -b "$T/galleta" -c "$T/galleta" "$@"; }
api() { web -H 'Content-Type: application/json' "https://tonatiuh.local/api/v1$1" "${@:2}"; }
sano() { [ "$(web -o /dev/null -w '%{http_code}' https://tonatiuh.local/)" = 200 ] && api /viva -o /dev/null -f; }
pol() { # la política de FORWARD (IPv4): de iptables si está; si no, de la tabla de nft que usa iptables-nft; sin nada, ACCEPT
  "${S[@]}" "sudo env PATH=/usr/sbin:/usr/bin:/sbin:/bin sh -s" <<'POL'
{ command -v iptables >/dev/null && iptables -S FORWARD 2>/dev/null | sed -n "s/^-P FORWARD //p"; } || { nft list chain ip filter FORWARD 2>/dev/null | grep -q "policy drop" && echo DROP || echo ACCEPT; }
POL
}

esperar 120 "${S[@]}" true || rojo "la Pi no contesta por SSH"
if [ -n "$imagen" ] && [ "${PREPARAR_IMAGEN:-}" = 1 ]; then
  # sin grabar la tarjeta: lo de la imagen, puesto en una Pi limpia como lo pone armar.sh, y a reiniciar
  "${S[@]}" '[ ! -e /opt/tonatiuh ] && ! command -v docker && ! command -v podman' >/dev/null 2>&1 || rojo "la Pi no está limpia (hay Tonatiuh o un motor)"
  scp -q -i "$PI_LLAVE" -o IdentitiesOnly=yes -o BatchMode=yes -o StrictHostKeyChecking=accept-new -o HashKnownHosts=yes -o UserKnownHostsFile="$K" "$paquete" "$aqui/../imagen-sd/primer-arranque.sh" \
    "$aqui/../imagen-sd/tonatiuh-primer-arranque.service" "$aqui/../imagen-sd/tonatiuh-nota.service" "$aqui/../imagen-sd/tonatiuh-nota.timer" "$PI_SSH:" || rojo "no se copió lo de la imagen"
  pol0=$(pol)   # la política de FORWARD antes de todo (el primer arranque instala el motor)
  preparado=1
  "${S[@]}" "sudo mkdir -p /opt/tonatiuh-paquete /usr/local/lib/tonatiuh && sudo tar -xzf ${paquete##*/} -C /opt/tonatiuh-paquete --no-same-owner &&
    sudo install -m 755 primer-arranque.sh /usr/local/lib/tonatiuh/ && sudo install -m 644 tonatiuh-primer-arranque.service tonatiuh-nota.service tonatiuh-nota.timer /etc/systemd/system/ &&
    sudo ln -sf /etc/systemd/system/tonatiuh-primer-arranque.service /etc/systemd/system/multi-user.target.wants/ &&
    rm -f ${paquete##*/} primer-arranque.sh tonatiuh-primer-arranque.service tonatiuh-nota.service tonatiuh-nota.timer" || rojo "no se pudo poner lo de la imagen"
  "${S[@]}" 'sudo reboot' >/dev/null 2>&1; sleep 30
  esperar 900 "${S[@]}" true || rojo "no volvió del reinicio tras poner lo de la imagen"
fi
if [ -n "$imagen" ]; then
  "${S[@]}" '[ -x /usr/local/lib/tonatiuh/primer-arranque.sh ]' >/dev/null 2>&1 || rojo "la Pi no arrancó de la imagen de SD"
else
  "${S[@]}" '[ ! -e /opt/tonatiuh ] && ! command -v docker && ! command -v podman' >/dev/null 2>&1 || rojo "la Pi no está limpia (hay Tonatiuh o un motor)"
fi
modelo=$("${S[@]}" "tr -d '\\0' </proc/device-tree/model | sed 's/ Rev.*//'")
codigo=$("${S[@]}" '. /etc/os-release; echo $VERSION_CODENAME')
grep -q 'Raspberry Pi' <<<"$modelo" || rojo "no es una Raspberry Pi"
como="Pi lista y limpia"; [ -z "$imagen" ] || como="Pi lista, arrancada de la imagen"
bien "$como" "$modelo; Raspberry Pi OS $codigo; kernel $("${S[@]}" 'uname -r')"

[ -n "${pol0:-}" ] || pol0=$(pol)   # la política de FORWARD antes del motor
# from here a red uninstalls — but only what this run put there (audit 0.3, G12): with an already-written card, the Pi is taken
# as ours only once we know its first start is still pending (nobody uses it yet); a Pi in use is never uninstalled
[ -n "$imagen" ] && [ "${PREPARAR_IMAGEN:-}" != 1 ] || instale=1
if [ -n "$imagen" ]; then
  # el primer arranque de la imagen: sin tocar nada, hasta que la nota diga el código (o que falló)
  listo() { "${S[@]}" "sudo grep -q 'One-time code' $nota"; }
  esperar 1800 listo || rojo "el primer arranque no terminó en 30 min: $("${S[@]}" "sudo head -1 $nota" 2>/dev/null)"
  "${S[@]}" "sudo grep -qE 'falló|failed' $nota" && rojo "el primer arranque falló: $("${S[@]}" "sudo head -1 $nota")"
  [ "$("${S[@]}" 'systemctl is-enabled tonatiuh-primer-arranque.service 2>/dev/null')" = disabled ] || rojo "la unidad de primer arranque sigue habilitada"
  "${S[@]}" '[ ! -e /opt/tonatiuh-paquete ]' || rojo "quedó la copia del paquete en /opt/tonatiuh-paquete"
  "${S[@]}" "sudo grep -Eq 'Certificate fingerprint|[0-9a-f]{64}' $nota" || rojo "la nota no trae la huella"
  motor=$("${S[@]}" 'sudo docker version --format "docker {{.Server.Version}}"' 2>/dev/null)
  [ -n "$motor" ] || rojo "no se sabe con qué motor quedó"
  if [ -z "${instale:-}" ]; then
    esperar 600 sano || rojo "la portada o /viva no contestan"
    [ "$(api /primer-arranque | jq -r .pendiente)" = true ] || rojo "la Pi ya está en uso (su primer arranque ya se terminó): no se toca"
    instale=1
  fi
  bien "primer arranque de la imagen" "$motor (lo instaló el primer arranque); código y huella en /boot/firmware; unidad deshabilitada; copia del paquete borrada"
else
scp -q -i "$PI_LLAVE" -o IdentitiesOnly=yes -o BatchMode=yes -o StrictHostKeyChecking=accept-new -o HashKnownHosts=yes -o UserKnownHostsFile="$K" "$paquete" "$PI_SSH:" || rojo "no se copió el paquete"
"${S[@]}" "tar xzf ${paquete##*/} && sudo sh $v/instalar.sh --si --instalar-motor --cortafuegos no" >"$T/instalar.log" 2>&1 ||
  rojo "instalar falló: $(tail -2 "$T/instalar.log" | tr '\n' ' ' | sed 's/[0-9]\{1,3\}\(\.[0-9]\{1,3\}\)\{3\}/<ip>/g')"
grep -qE '^(Listo|Ready): https://' "$T/instalar.log" || rojo "instalar no dijo «Listo» ni «Ready»"
motor=$("${S[@]}" 'sudo docker version --format "docker {{.Server.Version}}"' 2>/dev/null)
[ -n "$motor" ] || rojo "no se sabe con qué motor quedó"
bien "instalado" "$motor; instalar dijo «Listo»"
fi

esperar 600 sano || rojo "la portada o /viva no contestan"
bien "portada y API" "portada 200 y /api/v1/viva 200"

clave=$(head -c 18 /dev/urandom | base64 | tr -d '/+=') pin=$(shuf -i 100000-999999 -n 1)
if [ -z "$lectura" ]; then
  codigo1=$("${S[@]}" 'sudo tonatiuh estado' | sed -n 's/.*\(primer arranque\|first start\): \([A-Za-z0-9]\{8\}\).*/\2/p')
  if [ -n "$imagen" ]; then   # el de la nota en la tarjeta tiene que ser el mismo que da el núcleo
    enlanota=$("${S[@]}" "sudo sed -n 's/^One-time code[^:]*: *\([A-Za-z0-9]\{8\}\).*/\1/p' $nota")
    [ -n "$enlanota" ] && [ "$enlanota" = "$codigo1" ] || rojo "el código de /boot/firmware no es el del núcleo"
  fi
  [ -n "$codigo1" ] || rojo "tonatiuh estado no dio el código de un uso"
  ficha=$(api /primer-arranque/reclamar -d "{\"codigo\":\"$codigo1\"}" | jq -r .ficha)
  [ -n "$ficha" ] && [ "$ficha" != null ] || rojo "reclamar con el código no dio ficha"
  r=$(api /primer-arranque/terminar -o /dev/null -w '%{http_code}' -d "{\"ficha\":\"$ficha\",\"idioma\":\"es\",\"admin\":{\"usuario\":\"jefe\",\"contrasena\":\"$clave\"},\"pin\":\"$pin\",\"velocidad\":false}")
  [ "$r" = 204 ] || rojo "terminar el primer arranque dio $r"
  como="código reclamado, terminar 204"
else
  # lectura: sin PIN. El asistente lo exige, así que la cuenta sale de la consola (tonatiuh crear-admin, que lee la contraseña de
  # una terminal: ssh -tt y se la escribe dos veces) y el ejecutor se queda sin PIN: no puede escribir en nada
  # se contesta cuando aparece cada pregunta (el núcleo recién instalado tarda en pedirla); la contraseña nunca va al registro
  coproc CA { timeout 300 "${S[@]}" -tt 'sudo tonatiuh crear-admin jefe; echo "crear-admin=$?"' 2>&1; }
  ca=${CA_PID:-}   # bash lo borra en cuanto el coproc termina
  exec {ent}<&"${CA[0]}" {sal}>&"${CA[1]}"   # copias: bash cierra las del coproc en cuanto termina
  hecho=; pidio=0; trozo=
  while IFS= read -r -t 240 -d ':' trozo <&"$ent"; do
    case $trozo in
      *Contraseña* | *Repítela*) printf '%s\r' "$clave" >&"$sal"; pidio=$((pidio + 1)) ;;
      *crear-admin=*) hecho=${trozo##*crear-admin=} ;;
    esac
    case $trozo in *crear-admin=*) break ;; esac
    printf '%s\n' "$trozo" | tr -d '\r' >>"$T/crear-admin.log"
  done
  # el «crear-admin=N» llega sin «:» detrás: queda en el último trozo, el que read dejó al llegar al final
  [ -n "$hecho" ] || hecho=$(tr -d '\r' <<<"$trozo" | sed -n 's/.*crear-admin=\([0-9]*\).*/\1/p' | head -1)
  exec {ent}<&- {sal}>&-; wait "$ca" 2>/dev/null
  [ "$pidio" = 2 ] && [ "${hecho%%[!0-9]*}" = 0 ] || rojo "tonatiuh crear-admin no creó la cuenta (pidió $pidio veces la contraseña)"
  esperar 300 sano || rojo "tras crear-admin, la portada o /viva no contestan"
  como="cuenta por tonatiuh crear-admin, sin PIN"
fi
[ "$(api /sesion -o /dev/null -w '%{http_code}' -d "{\"usuario\":\"jefe\",\"contrasena\":\"$clave\"}")" = 200 ] || rojo "no se pudo entrar con la cuenta nueva"
bien "primer arranque" "$como, sesión 200"

# ejecutor_inerte: sin PIN y sin más configuración que la de fábrica (solo los nombres de las llaves; nada de secretos se lee)
ejecutor_inerte() {
  "${S[@]}" 'sudo test ! -s /opt/tonatiuh/pin/pin.env && sudo python3 -I -c "import json,sys; k=set(json.load(open(\"/opt/tonatiuh/config/ejecutor.json\"))); sys.exit(bool(k - {\"socket\",\"llave\",\"secretos\",\"pin\",\"protegidos\",\"diario\",\"tftp\",\"ipPropia\",\"lan\"}))"'
}
if [ -n "$lectura" ]; then
  ejecutor_inerte || rojo "el ejecutor tiene PIN o bloques: se aborta sin leer la casa"
  bien "ejecutor inerte" "sin PIN y sin bloques: no puede escribir en ningún equipo"
fi

# «En tu red» en una LAN real: solo se cuenta, nunca se guarda lo que muestra
cuantos() { api /red/observados | jq '[.. | objects | select(.ip?)] | length' 2>/dev/null || echo 0; }
hasta=$((SECONDS + 300)); n=0
until [ "$n" -ge 1 ]; do n=$(cuantos); [ "$n" -ge 1 ] || { [ $SECONDS -lt $hasta ] || rojo "«En tu red» vacía"; sleep 15; }; done
bien "«En tu red»" "$n equipos vistos (solo el conteo)"

if [ -n "$lectura" ]; then
  # cámaras ONVIF: solo el Probe de WS-Discovery (no escribe en ninguna)
  # se exige; EXIGIR_ONVIF=0 solo si falta el arreglo de wsd (Backend 2774c2f: antes, wsd.json salía 0600 y el recolector no lo leía). Backend arregla wsd.json (lo escribe 0600 y el recolector no lo lee): se anota, no es rojo
  hasta=$((SECONDS + 180)); nc=0
  until [ "$nc" -ge 1 ]; do
    nc=$(api /camaras/descubrir -X POST | jq '.datos | length' 2>/dev/null || echo 0)
    [ "$nc" -ge 1 ] || [ $SECONDS -lt $hasta ] || [ "${EXIGIR_ONVIF:-1}" = 0 ] || rojo "WS-Discovery no vio cámaras ONVIF"
    [ "$nc" -ge 1 ] || [ $SECONDS -lt $hasta ] || break
    [ "$nc" -ge 1 ] || sleep 65
  done
  if [ "$nc" -ge 1 ]; then bien "cámaras ONVIF" "$nc contestaron al WS-Discovery (solo el conteo)"
  else bien "cámaras ONVIF" "pendiente del arreglo de wsd (Backend): Tonatiuh vio 0; no se exige"; fi
  # módem e impresora: lectura-descubre.py los busca y escribe sus bloques en la Pi; aquí solo llega «upnp=N ipp=N»
  scp -q -i "$PI_LLAVE" -o IdentitiesOnly=yes -o BatchMode=yes -o StrictHostKeyChecking=accept-new -o HashKnownHosts=yes -o UserKnownHostsFile="$K" "$aqui/lectura-descubre.py" "$PI_SSH:" || rojo "no se copió lectura-descubre.py"
  # 0.2: el ayudante entra a la API de la misma Pi (la contraseña va por la entrada, nunca en la línea de órdenes), prueba cada
  # bloque y lo pone; el recolector lo rearma en caliente
  hallado=$(printf '%s\n' "$clave" | "${S[@]}" 'python3 -I lectura-descubre.py jefe; rm -f lectura-descubre.py')
  [ "$hallado" = "upnp=1 ipp=1 probar-upnp=ok probar-ipp=ok" ] || rojo "el módem UPnP o la impresora IPP: no se hallaron o su prueba falló ($hallado)"
  # leyó: estado ok (o aviso) y una entrega guardada (mayorKb); upnp necesita dos vueltas de un minuto, ipp lee cada 5
  leyo() { api /ajustes/conectores | jq -e --arg i "$1" '[.. | objects | select(.id? == $i)][0] | (.estado == "ok" or .estado == "aviso") and .mayorKb != null' >/dev/null 2>&1; }
  for c in upnp ipp internet; do
    esperar 600 leyo "$c" || rojo "el conector $c no leyó en 10 min ($(api /ajustes/conectores | jq -r --arg i "$c" '[.. | objects | select(.id? == $i)][0] | "estado \(.estado), entrega \(if .mayorKb == null then "ninguna" else "sí" end)"' 2>/dev/null))"
  done
  # sondas: sin inventario no tiene a quién medir. Backend hará que mida el gateway de la ruta por defecto; hasta entonces,
  # EXIGIR_SONDAS=0 lo anota sin exigirlo (no se aprueban equipos para forzarlo: la celda prueba lo que vive un usuario nuevo)
  if [ "${EXIGIR_SONDAS:-1}" = 1 ]; then
    esperar 300 leyo sondas || rojo "sondas no leyó en 5 min ($(api /ajustes/conectores | jq -r '[.. | objects | select(.id? == "sondas")][0] | "estado \(.estado)"' 2>/dev/null))"
    # sin inventario mide 1 objetivo, la puerta de enlace: la nota de su fuente lo dice y su latencia sale como métrica
    nota=$(api /ajustes/fuentes | jq -r '[.. | objects | select(.id? == "sondas")][0].nota // empty' 2>/dev/null)
    [ "$nota" = fuente.sondas.puerta ] || rojo "la fuente sondas no dice que mide la puerta de enlace (nota «$nota»)"
    tiene_metrica() { api /operacion/metricas | jq -e 'index("net.puerta.latencia") != null' >/dev/null 2>&1; }
    esperar 120 tiene_metrica || rojo "no hay métrica net.puerta.latencia"
    sondas="sondas leyó (1 objetivo, la puerta de enlace: nota fuente.sondas.puerta y métrica net.puerta.latencia)"
  else
    sondas="sondas pendiente del arreglo de Backend ($(api /ajustes/conectores | jq -r '[.. | objects | select(.id? == "sondas")][0].estado' 2>/dev/null))"
  fi
  bien "conectores de lectura" "upnp, ipp e internet leyeron (estado y entrega guardada); $sondas"
fi

h=$(api /operacion/host)
[ "$(jq -r .esRaspberry <<<"$h")" = true ] || rojo "el conector host no reconoce la Raspberry Pi"
temp=$(jq -r '.temperatura // empty' <<<"$h"); [ -n "$temp" ] || rojo "el conector host no da la temperatura"
bajo=$(jq -r '.bajoVoltajeAhora' <<<"$h"); desde=$(jq -r '.bajoVoltajeDesdeArranque' <<<"$h")
# «ahora» sale de la alarma de hwmon (rpi_volt); «desde el arranque» solo existe con get_throttled (kernels viejos): puede venir nulo
[ "$bajo" = true ] || [ "$bajo" = false ] || rojo "el conector host no da el bajo voltaje de ahora"
bien "conector host" "esRaspberry; temperatura $temp °C; bajo voltaje ahora: $bajo (sin su fuente es esperado), desde el arranque: $desde"

if [ -z "$lectura" ]; then
arranque1=$("${S[@]}" 'cat /proc/sys/kernel/random/boot_id')
"${S[@]}" 'sudo reboot' >/dev/null 2>&1; sleep 30
esperar 900 "${S[@]}" true || rojo "no volvió del reinicio"
arranque2=$("${S[@]}" 'cat /proc/sys/kernel/random/boot_id')
[ -n "$arranque2" ] && [ "$arranque1" != "$arranque2" ] || rojo "la Pi no se reinició de verdad (mismo boot_id)"
esperar 900 sano || rojo "tras reiniciar, la portada o /viva no contestan"
[ "$(api /sesion -o /dev/null -w '%{http_code}' -d "{\"usuario\":\"jefe\",\"contrasena\":\"$clave\"}")" = 200 ] || rojo "tras reiniciar no entra la cuenta creada"
[ "$(api /primer-arranque | jq -r .pendiente)" = false ] || rojo "tras reiniciar el primer arranque volvió a estar pendiente"
bien "reinicio" "boot_id ${arranque1:0:8} → ${arranque2:0:8}; la cuenta entra; asistente cerrado"
fi
[ -z "$lectura" ] || ejecutor_inerte || rojo "al terminar, el ejecutor tiene PIN o bloques"

"${S[@]}" 'sed -n "s/^  {\"tipo\": \"\([a-z]*\)\", \"valor\": \"\([^\"]*\)\"},$/\1 \2/p" /opt/tonatiuh/instalacion.json' >"$T/manifiesto.txt"
[ -s "$T/manifiesto.txt" ] || rojo "no se pudo leer el manifiesto"
# con la imagen grabada, el motor ya estaba al empezar la celda: la política de antes es la que anotó el instalador
if [ -n "$imagen" ] && [ "${PREPARAR_IMAGEN:-}" != 1 ]; then a=$(sed -n 's/^politica iptables:FORWARD://p' "$T/manifiesto.txt"); [ -z "$a" ] || pol0=$a; fi
"${S[@]}" "echo 'borrar datos' >/tmp/respuesta && sudo env TONATIUH_TTY=/tmp/respuesta tonatiuh desinstalar --si --borrar-datos; rm -f /tmp/respuesta ${paquete##*/}; rm -rf $v" >"$T/desinstalar.log" 2>&1 ||
  rojo "desinstalar falló"
sobra=$("${S[@]}" 'while read -r tipo valor; do
    case $tipo in
      archivo | dir | estado) sudo test ! -e "$valor" || echo x ;;
      grupo) ! grep -q "^$valor:" /etc/group || echo x ;;
      paquete | arrastre) dpkg-query -W -f "\${Status}" "${valor#*:}" 2>/dev/null | grep -q "ok installed" && echo x ;;   # en una Pi limpia, nada depende de lo de arrastre
    esac
  done; true' <"$T/manifiesto.txt" | wc -l) || rojo "no se pudo revisar lo que quedó: falló el SSH"
[ "$sobra" = 0 ] || rojo "desinstalar dejó $sobra cosas del manifiesto"
# sin reiniciar: ni docker0 ni nada de dockerd (en la Pi limpia, DOCKER-USER tampoco es del usuario; solo se cuentan renglones), y la
# política de FORWARD como antes de instalar
# como root y con /usr/sbin en el PATH: iptables y nft viven ahí, y sin él «command -v» fallaba y la revisión no se hacía
red=$("${S[@]}" "sudo env PATH=/usr/sbin:/usr/bin:/sbin:/bin sh -s" <<'REVISA' | wc -l
ip link show docker0 2>/dev/null | head -1
for i in iptables ip6tables; do command -v $i >/dev/null || continue; for t in filter nat raw mangle; do $i -t $t -S 2>/dev/null | grep -i docker; done; done
command -v nft >/dev/null && nft list ruleset 2>/dev/null | grep -i docker; true
REVISA
) || rojo "no se pudo revisar lo que quedó: falló el SSH"
# con la imagen, el motor no es de Tonatiuh: se queda, y con él su red
if [ -n "$imagen" ] && ! grep -qE '^paquete [a-z]*:(docker\.io|docker-ce|docker|moby-engine)$' "$T/manifiesto.txt"; then red=0; fi
[ "$red" = 0 ] || rojo "desinstalar dejó $red renglones de la red de Docker sin reiniciar"
pol1=$(pol); [ "$pol1" = "$pol0" ] || rojo "la política de FORWARD quedó en $pol1 (antes de instalar: $pol0)"
quedan=$("${S[@]}" 'command -v docker >/dev/null && for o in "ps -a" images "volume ls" "network ls"; do sudo docker $o -q --filter label=proyecto=tonatiuh-producto; done; true' | wc -l) || rojo "no se pudo revisar lo que quedó: falló el SSH"
[ "$quedan" = 0 ] || rojo "quedaron $quedan contenedores, imágenes, volúmenes o redes"
bien "desinstalado y la Pi limpia" "$(wc -l <"$T/manifiesto.txt") cosas del manifiesto, ninguna queda; sin docker0 ni reglas de Docker; FORWARD en $pol1, como antes"

[ "$paso" = "$total" ] || rojo "solo hubo $paso de $total pasos"
quitar_preparado   # con PREPARAR_IMAGEN=1, lo de la imagen se quita: la Pi queda como estaba
verde=1; echo "  ✓ $celda: verde"
fin verde "$(cut -f3 "$T/pasos.tsv" | paste -sd ';' | sed 's/|/\//g' | cut -c1-400)"
