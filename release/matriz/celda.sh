#!/bin/bash
# Una celda de la matriz: una VM desechable de esa distro (QEMU, red aislada: sin la LAN de la casa; a internet solo por proxy.py),
# con la LAN simulada dentro (red-simulada.sh). Humo: instalar, portada, reclamar con el código, «En tu red» con los simulados,
# reiniciar y que todo vuelva, desinstalar sin dejar nada. Se detiene en la primera roja y deja el diagnóstico.
# Uso: celda.sh <celda> <tonatiuh-<versión>.tar.gz>     (la imagen base sale de traer.sh)
set -uo pipefail
aqui=$(cd "$(dirname "$0")" && pwd)
celda=${1:?uso: celda.sh <celda> <paquete.tar.gz>}; paquete=$(readlink -f "${2:?uso: celda.sh <celda> <paquete.tar.gz>}")
vm=$HOME/.cache/tonatiuh-producto/vm
url=$(awk -v c="$celda" '$1 == c { print $2 }' "$aqui/celdas.txt")
[ -n "$url" ] || { echo "celda desconocida: $celda" >&2; exit 2; }
base=$vm/$celda.${url##*.}
[ -f "$base" ] || { echo "falta la imagen de $celda: release/matriz/traer.sh $celda" >&2; exit 2; }
arq=${celda##*-}
T=$vm/corrida/$celda; rm -rf "$T"; mkdir -p "$T"
v=$(tar -xzOf "$paquete" --wildcards '*/version.txt' | sed -n 's/^version=//p')
libre() { python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])'; }
PSSH=$(libre) PWEB=$(libre) PPROXY=$(libre)
paso=0
# bien <paso> <evidencia>: el paso queda en pasos.tsv con su evidencia; sin evidencia no es verde (matriz.sh lo revisa)
bien() { paso=$((paso + 1)); printf '%s\t%s\t%s\n' "$paso" "$1" "${2:-}" >>"$T/pasos.tsv"; echo "  ✓ $celda $paso. $1: ${2:-}"; }
rojo() { echo "  ✗ $celda: $1 (diagnóstico en $T)"; diagnostico; exit 1; }

python3 -I "$aqui/proxy.py" "$PPROXY" </dev/null >/dev/null 2>"$T/proxy.log" & proxy=$!   # sin heredar la salida: con MANTENER=1 la tubería de quien llama se cerraría nunca
# MANTENER=1: si la celda sale roja, la VM y su proxy se quedan encendidos para mirar dentro (dice cómo entrar)
fin() {
  if [ "${MANTENER:-}" = 1 ] && [ "${verde:-}" != 1 ]; then echo "  VM encendida: ssh -i $T/llave -p $PSSH root@127.0.0.1 (apagar: kill $(cat "$T/qemu.pid") $proxy)"; return; fi
  [ -f "$T/qemu.pid" ] && kill "$(cat "$T/qemu.pid")" 2>/dev/null; kill "$proxy" 2>/dev/null; rm -f "$T/disco.qcow2"
}
trap fin EXIT

# la VM: disco de capa sobre la imagen base, llave de un uso y cloud-init en un ISO
ssh-keygen -q -t ed25519 -N '' -f "$T/llave"
b64() { base64 -w0 "$1"; }
cat >"$T/user-data" <<EOF
#cloud-config
disable_root: false
ssh_pwauth: false
users:
  - name: root
    ssh_authorized_keys: ["$(cat "$T/llave.pub")"]
# root con una contraseña al azar que nadie usa (ssh_pwauth: false): sin PAM (Alpine), OpenSSH no deja entrar a una cuenta bloqueada ni con llave
chpasswd: {expire: false, users: [{name: root, password: "$(head -c 24 /dev/urandom | base64 | tr -d '/+=')", type: text}]}
write_files:
  - {path: /opt/simulados/modem.py, encoding: b64, content: $(b64 "$aqui/../pruebas/modem.py")}
  - {path: /opt/simulados/tplink.py, encoding: b64, content: $(b64 "$aqui/../pruebas/tplink.py")}
  - {path: /usr/local/sbin/red-simulada.sh, permissions: '0755', encoding: b64, content: $(b64 "$aqui/red-simulada.sh")}
bootcmd:
  - [sh, -c, "[ -x /usr/local/sbin/red-simulada.sh ] && /usr/local/sbin/red-simulada.sh || true"]
  - [sh, -c, "{ echo '== arranque de la celda'; ip -4 addr; } >/dev/ttyS0 2>&1 || true"]
  # sin NTP en la red aislada, systemd-time-wait-sync (Arch) nunca termina y detiene multi-user.target y sshd
  # sin «mask»: recarga systemd en pleno arranque y congela Debian y Ubuntu; bootcmd corre en cada arranque, también tras reiniciar
  - [sh, -c, "command -v systemctl >/dev/null && systemctl --no-block stop systemd-time-wait-sync.service || true"]
  # sin DNS en la red aislada algunas imágenes no crean resolv.conf, y sin él el DNS de Podman (aardvark-dns) no arranca
  - [sh, -c, "[ -e /etc/resolv.conf ] || echo 'nameserver 10.0.2.3' >/etc/resolv.conf"]
  # openSUSE aarch64: el CDN (cdn.opensuse.org) dio 500 en la metadata de oss en varias corridas seguidas; el arnés (no el producto)
  # la baja directo del servidor oficial de openSUSE, sin CDN
  - [sh, -c, "[ \"\$(uname -m)\" = aarch64 ] && [ -d /etc/zypp/repos.d ] && sed -i 's|//download.opensuse.org/|//downloadcontent.opensuse.org/|' /etc/zypp/repos.d/*.repo || true"]
runcmd:
  - [sh, /usr/local/sbin/red-simulada.sh]
  - [sh, -c, "{ echo '== diagnóstico de la celda'; ip -4 addr; ss -ltn; ls -la /root/.ssh; } >/dev/ttyS0 2>&1 || true"]
EOF
printf 'instance-id: %s\nlocal-hostname: tonatiuh-prueba\n' "$celda-$$" >"$T/meta-data"
genisoimage -quiet -output "$T/semilla.iso" -volid cidata -joliet -rock "$T/user-data" "$T/meta-data"
formato=$(qemu-img info --output=json "$base" | jq -r .format)
qemu-img create -q -f qcow2 -F "$formato" -b "$base" "$T/disco.qcow2" 20G
red="user,id=n0,restrict=on,hostfwd=tcp:127.0.0.1:$PSSH-:22,hostfwd=tcp:127.0.0.1:$PWEB-:443,guestfwd=tcp:10.0.2.100:3128-cmd:nc 127.0.0.1 $PPROXY"
case $arq in
  amd64) qemu=(qemu-system-x86_64 -enable-kvm -cpu host) ;;
  arm64) qemu=(qemu-system-aarch64 -machine virt -cpu max -bios "${AAVMF:-/usr/share/edk2/aarch64/QEMU_EFI.fd}") ;;
esac
"${qemu[@]}" -m 2048 -smp 2 -display none -daemonize -pidfile "$T/qemu.pid" -serial "file:$T/consola.log" \
  -drive "file=$T/disco.qcow2,if=virtio" -drive "file=$T/semilla.iso,if=virtio,format=raw,readonly=on" \
  -netdev "$red" -device virtio-net-pci,netdev=n0 || rojo "QEMU no arrancó"

S=(ssh -q -i "$T/llave" -p "$PSSH" -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o ConnectTimeout=10 -o BatchMode=yes root@127.0.0.1)
esperar() { # segundos orden…: hasta que la orden salga bien
  local hasta=$((SECONDS + $1)); shift
  until "$@" >/dev/null 2>&1; do [ $SECONDS -lt $hasta ] || return 1; sleep 5; done
}
proxy_env="http_proxy=http://10.0.2.100:3128 https_proxy=http://10.0.2.100:3128 HTTP_PROXY=http://10.0.2.100:3128 HTTPS_PROXY=http://10.0.2.100:3128"
web() { curl -sk --max-time 20 --resolve "tonatiuh.local:$PWEB:127.0.0.1" -H "Host: tonatiuh.local" -b "$T/galleta" -c "$T/galleta" "$@"; }
api() { web -H 'Content-Type: application/json' "https://tonatiuh.local:$PWEB/api/v1$1" "${@:2}"; }
sano() { [ "$(web -o /dev/null -w '%{http_code}' "https://tonatiuh.local:$PWEB/")" = 200 ] && api /viva -o /dev/null -f; }
diagnostico() {
  "${S[@]}" 'tonatiuh estado; tonatiuh registro 2>&1 | tail -150; ip -4 route; cat /var/log/simulado-*.log
    ls -laZ /opt/tonatiuh /opt/tonatiuh/datos; getenforce; grep denied /var/log/audit/audit.log 2>/dev/null | tail -20
    ip neigh; cat /proc/net/arp
    systemctl status sshd ssh 2>/dev/null | head -20; journalctl -u tonatiuh.service --no-pager 2>/dev/null | tail -60' >"$T/dentro.log" 2>&1 || true
}

esperar 900 "${S[@]}" true || rojo "la VM no contestó por SSH"
"${S[@]}" 'cloud-init status --wait' >/dev/null 2>&1
esperar 120 "${S[@]}" 'ip -4 route show default | grep -q simlan' || rojo "sin la LAN simulada"
bien "VM arriba, aislada, con la LAN simulada" "kernel $("${S[@]}" 'uname -r'); ruta por defecto por simlan"

scp -q -i "$T/llave" -P "$PSSH" -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null "$paquete" root@127.0.0.1:/root/ || rojo "no se copió el paquete"
"${S[@]}" "cd /root && tar xzf ${paquete##*/}" || rojo "no se desempacó el paquete"
pol0=$("${S[@]}" '{ command -v iptables >/dev/null && iptables -S FORWARD 2>/dev/null | sed -n "s/^-P FORWARD //p"; } || { nft list chain ip filter FORWARD 2>/dev/null | grep -q "policy drop" && echo DROP || echo ACCEPT; }')   # la política de FORWARD antes del motor
instalar() { "${S[@]}" "cd /root && env $proxy_env sh $v/instalar.sh --si --instalar-motor --cortafuegos si" >>"$T/instalar.log" 2>&1; }
instalar; e=$? kernel=
# Arch: si su -Syu trajo un kernel nuevo, el instalador para con 3 y pide reiniciar y repetir la misma orden; eso hace un usuario
if [ $e = 3 ] && grep -qE 'Arch actualizó el kernel|Arch updated the kernel' "$T/instalar.log"; then
  b1=$("${S[@]}" 'cat /proc/sys/kernel/random/boot_id'); "${S[@]}" 'reboot' >/dev/null 2>&1; sleep 20
  esperar 900 "${S[@]}" true || rojo "no volvió del reinicio que pidió el kernel nuevo"
  [ "$("${S[@]}" 'cat /proc/sys/kernel/random/boot_id')" != "$b1" ] || rojo "no se reinició para el kernel nuevo (mismo boot_id)"
  instalar; e=$? kernel="; kernel nuevo: reinició a la mitad y repitió la orden ($("${S[@]}" 'uname -r'))"
fi
[ $e = 0 ] || rojo "instalar falló: $(tail -3 "$T/instalar.log" | tr '\n' ' ')"
grep -qE '^(Listo|Ready): https://' "$T/instalar.log" || rojo "instalar no dijo «Listo» ni «Ready»"
motor=$("${S[@]}" '. /opt/tonatiuh/tonatiuh.env; [ "$TONATIUH_MOTOR" = docker ] && docker version --format "docker {{.Server.Version}}" || podman version --format "podman {{.Client.Version}}"' 2>/dev/null)
[ -n "$motor" ] || rojo "no se sabe con qué motor quedó"
bien "instalado" "$motor; instalar dijo «Listo»$kernel"

esperar 300 sano || rojo "la portada o /viva no contestan"
bien "portada y API" "portada 200 y /api/v1/viva 200"

codigo=$("${S[@]}" 'tonatiuh estado' | sed -n 's/.*\(primer arranque\|first start\): \([A-Za-z0-9]\{8\}\).*/\2/p')
[ -n "$codigo" ] || rojo "tonatiuh estado no dio el código de un uso"
ficha=$(api /primer-arranque/reclamar -d "{\"codigo\":\"$codigo\"}" | jq -r .ficha)
[ -n "$ficha" ] && [ "$ficha" != null ] || rojo "reclamar con el código no dio ficha"
clave=$(head -c 18 /dev/urandom | base64 | tr -d '/+=') pin=$(shuf -i 100000-999999 -n 1)
r=$(api /primer-arranque/terminar -o /dev/null -w '%{http_code}' -d "{\"ficha\":\"$ficha\",\"idioma\":\"es\",\"admin\":{\"usuario\":\"jefe\",\"contrasena\":\"$clave\"},\"pin\":\"$pin\",\"velocidad\":false}")
[ "$r" = 204 ] || rojo "terminar el primer arranque dio $r"
[ "$(api /sesion -o /dev/null -w '%{http_code}' -d "{\"usuario\":\"jefe\",\"contrasena\":\"$clave\"}")" = 200 ] || rojo "no se pudo entrar con la cuenta nueva"
bien "primer arranque" "código reclamado, terminar 204, sesión 200"

vistos() { api /red/observados | jq -r '.. | .ip? // empty' 2>/dev/null | grep -c '^10\.66\.0\.\(10\|11\|254\)$'; }
hasta=$((SECONDS + 300))
until [ "$(vistos)" -ge 2 ]; do
  [ $SECONDS -lt $hasta ] || { api /red/observados >"$T/observados.json"; rojo "«En tu red» no muestra los simulados"; }
  sleep 10
done
bien "«En tu red»" "$(vistos) de 3 aparatos simulados"

arranque1=$("${S[@]}" 'cat /proc/sys/kernel/random/boot_id')
"${S[@]}" 'reboot' >/dev/null 2>&1; sleep 20
esperar 900 "${S[@]}" true || rojo "no volvió del reinicio"
arranque2=$("${S[@]}" 'cat /proc/sys/kernel/random/boot_id')
[ -n "$arranque2" ] && [ "$arranque1" != "$arranque2" ] || rojo "la VM no se reinició de verdad (mismo boot_id)"
esperar 600 sano || rojo "tras reiniciar, la portada o /viva no contestan"
"${S[@]}" 'tonatiuh estado' >"$T/estado-reinicio.txt" 2>&1
grep -Eq 'unhealthy|Exited|Restarting' "$T/estado-reinicio.txt" && rojo "tras reiniciar hay servicios mal: $(grep -E 'unhealthy|Exited|Restarting' "$T/estado-reinicio.txt" | head -3)"
# los datos siguen: la misma cuenta entra y el asistente del primer arranque ya no existe
[ "$(api /sesion -o /dev/null -w '%{http_code}' -d "{\"usuario\":\"jefe\",\"contrasena\":\"$clave\"}")" = 200 ] || rojo "tras reiniciar no entra la cuenta creada"
api /primer-arranque -w '\n%{http_code}\n' >"$T/primer-tras-reinicio.txt"
[ "$(head -1 "$T/primer-tras-reinicio.txt" | jq -r .pendiente 2>/dev/null)" = false ] ||
  rojo "tras reiniciar /primer-arranque dice: $(tr '\n' ' ' <"$T/primer-tras-reinicio.txt")"
bien "reinicio" "boot_id ${arranque1:0:8} → ${arranque2:0:8}; la cuenta entra; asistente cerrado"

# lo que Tonatiuh anotó que tocó (archivos, carpetas, estado del motor y paquetes pedidos): eso, y solo eso, tiene que irse
"${S[@]}" 'sed -n "s/^  {\"tipo\": \"\([a-z]*\)\", \"valor\": \"\([^\"]*\)\"},$/\1 \2/p" /opt/tonatiuh/instalacion.json' >"$T/manifiesto.txt"
[ -s "$T/manifiesto.txt" ] || rojo "no se pudo leer el manifiesto antes de desinstalar"
"${S[@]}" "echo 'borrar datos' >/root/respuesta && TONATIUH_TTY=/root/respuesta tonatiuh desinstalar --si --borrar-datos" >"$T/desinstalar.log" 2>&1 ||
  rojo "desinstalar falló: $(tail -3 "$T/desinstalar.log" | tr '\n' ' ')"
sobra=$("${S[@]}" 'while read -r tipo valor; do
    case $tipo in
      archivo | dir | estado) [ ! -e "$valor" ] || echo "$valor" ;;
      grupo) ! grep -q "^$valor:" /etc/group || echo "grupo $valor" ;;
      paquete | arrastre) g=${valor%%:*} p=${valor#*:}   # en una VM recién hecha, nada ajeno necesita lo de arrastre
        case $g in
          apt) dpkg-query -W -f "\${Status}" "$p" 2>/dev/null | grep -q "ok installed" && echo "paquete $p" ;;
          dnf | zypper) rpm -q "$p" >/dev/null 2>&1 && echo "paquete $p" ;;
          pacman) pacman -Q "$p" >/dev/null 2>&1 && echo "paquete $p" ;;
          apk) apk info -e "$p" >/dev/null 2>&1 && echo "paquete $p" ;;
        esac ;;
    esac
  done; true' <"$T/manifiesto.txt") || rojo "no se pudo revisar lo que quedó: falló el SSH"
[ -z "$sobra" ] || rojo "desinstalar dejó: $(head -5 <<<"$sobra" | tr '\n' ' ')"
# si se fue un Docker que puso Tonatiuh, sin reiniciar tampoco quedan docker0 ni nada de dockerd (en una VM nueva, DOCKER-USER tampoco es
# del usuario) y la política de FORWARD vuelve a la de antes de instalar
red=0
if grep -qE '^paquete [a-z]*:(docker\.io|docker-ce|docker|moby-engine)$' "$T/manifiesto.txt"; then
  red=$("${S[@]}" '{ ip link show docker0 2>/dev/null | head -1
    for i in iptables ip6tables; do command -v $i >/dev/null || continue; for t in filter nat raw mangle; do $i -t $t -S 2>/dev/null | grep -iE "docker"; done; done
    command -v nft >/dev/null && nft list ruleset 2>/dev/null | grep -iE "docker"; } | wc -l') || rojo "no se pudo revisar lo que quedó: falló el SSH"
  [ "$red" = 0 ] || rojo "desinstalar dejó $red renglones de la red de Docker (docker0 o reglas) sin reiniciar"
  pol1=$("${S[@]}" '{ command -v iptables >/dev/null && iptables -S FORWARD 2>/dev/null | sed -n "s/^-P FORWARD //p"; } || { nft list chain ip filter FORWARD 2>/dev/null | grep -q "policy drop" && echo DROP || echo ACCEPT; }')
  [ "$pol1" = "$pol0" ] || rojo "la política de FORWARD quedó en $pol1 (antes de instalar: $pol0)"
  red="; docker0 y reglas de Docker: ninguna; FORWARD en $pol1, como antes"
fi
quedan=$("${S[@]}" 'for m in docker podman; do command -v $m >/dev/null || continue; for o in "ps -a" images "volume ls" "network ls"; do $m $o -q --filter label=proyecto=tonatiuh-producto 2>/dev/null; done; done; true') || rojo "no se pudo revisar lo que quedó: falló el SSH"
[ -z "$quedan" ] || rojo "quedaron contenedores, imágenes, volúmenes o redes: $quedan"
bien "desinstalado" "$(wc -l <"$T/manifiesto.txt") cosas del manifiesto, ninguna queda; nada con la etiqueta en el motor${red#0}"
verde=1; echo "  ✓ $celda: verde"
