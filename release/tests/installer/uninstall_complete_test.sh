#!/bin/bash
# Instalar y desinstalar: sin --borrar-datos se quedan solo los datos; con él, el sistema queda como estaba. Nada ajeno se toca.
source "$(dirname "$0")/common.sh"
echo "desinstalar completo"
for d in debian-13 alpine-3.23; do
  preparar "$d"; con_docker; mkdir -p "$SIS/etc/avahi/services"
  [ "$d" = alpine-3.23 ] && rm -rf "$SIS/run/systemd"
  echo "imagen-ajena:1" >"$ESTADO/imagenes"; antes=$(foto)
  tonatiuh instalar --si --cortafuegos no >"$tmp/s" 2>&1 || { mal "$d: instalar falló"; cat "$tmp/s"; continue; }
  [ -f "$RAIZ/instalacion.json" ] && bien "$d: hay manifiesto" || mal "$d: sin manifiesto"
  grep -q '"tipo": "imagen", "valor": "tonatiuh-producto/nucleo:0.1.0"' "$RAIZ/instalacion.json" && bien "$d: anota las imágenes" || mal "$d: imágenes"
  [ -x "$SIS/usr/local/bin/tonatiuh" ] && [ -f "$SIS/etc/avahi/services/tonatiuh.service" ] && bien "$d: CLI y avahi" || mal "$d: CLI o avahi"
  echo "dato" >"$RAIZ/datos/tonatiuh.db"
  echo '{"Gi0/1": "editado"}' >"$RAIZ/secretos/ejecutor/protegidos.json"; echo "u:h" >"$RAIZ/agentes/agentes.passwd"
  tonatiuh desinstalar --si >"$tmp/s" 2>&1 || { mal "$d: desinstalar falló"; cat "$tmp/s"; }
  [ -f "$RAIZ/datos/tonatiuh.db" ] && [ -d "$RAIZ/secretos" ] && bien "$d: sin --borrar-datos, los datos se quedan" || mal "$d: borró datos"
  grep -q editado "$RAIZ/secretos/ejecutor/protegidos.json" 2>/dev/null && [ -s "$RAIZ/agentes/agentes.passwd" ] &&
    bien "$d: tampoco los archivos de datos que anotó el instalador (protegidos.json, agentes.passwd)" || mal "$d: borró archivos de datos anotados"
  [ ! -e "$SIS/usr/local/bin/tonatiuh" ] && [ ! -e "$SIS/etc/avahi/services/tonatiuh.service" ] && [ ! -e "$RAIZ/compose" ] && [ ! -e "$RAIZ/config" ] &&
    bien "$d: lo demás se fue" || mal "$d: quedaron CLI, avahi, compose o config"
  ! grep -qE '"tipo": "(imagen|systemd|openrc)"' "$RAIZ/instalacion.json" && ! grep -qE "\"tipo\": \"archivo\", \"valor\": \"($RAIZ/(config|compose|tonatiuh)|$SIS/usr|$SIS/etc)" "$RAIZ/instalacion.json" &&
    grep -q "\"valor\": \"$RAIZ/datos\"" "$RAIZ/instalacion.json" &&
    bien "$d: el manifiesto se queda solo con los datos" || mal "$d: manifiesto: $(cat "$RAIZ/instalacion.json")"
  grep -qx 'imagen-ajena:1' "$ESTADO/imagenes" && ! grep -q tonatiuh-producto "$ESTADO/imagenes" && bien "$d: quita sus imágenes y deja la ajena" || mal "$d: imágenes: $(cat "$ESTADO/imagenes")"
  grep -q 'docker compose .* down' "$LOG" && bien "$d: baja los contenedores con su proyecto" || mal "$d: no bajó los contenedores"
  grep -q "^docker ps -aq --filter label=proyecto=tonatiuh-producto" "$LOG" && bien "$d: aunque compose down falle, busca sus contenedores por etiqueta" || mal "$d: no buscó sus contenedores por etiqueta"
  grep -q "^docker network ls -q --filter label=proyecto=tonatiuh-producto" "$LOG" && grep -q "^docker volume ls -q --filter label=proyecto=tonatiuh-producto" "$LOG" &&
    bien "$d: busca y quita las redes y volúmenes con su etiqueta (Podman no los quita con down)" || mal "$d: no buscó redes ni volúmenes con su etiqueta"
  # reinstalar sobre los datos y luego borrarlo todo
  tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1 || mal "$d: reinstalar falló"
  echo nada >"$TONATIUH_TTY"
  if tonatiuh desinstalar --si --borrar-datos >/dev/null 2>&1; then mal "$d: sin escribir «borrar datos» no debía borrar"; fi
  [ -f "$RAIZ/datos/tonatiuh.db" ] && bien "$d: sin la frase, los datos se quedan" || mal "$d: borró sin la frase"
  echo "borrar datos" >"$TONATIUH_TTY"
  tonatiuh desinstalar --si --borrar-datos >/dev/null 2>&1 || mal "$d: desinstalar --borrar-datos falló"
  [ "$(foto)" = "$antes" ] && bien "$d: con --borrar-datos el sistema queda como estaba" || mal "$d: diferencias: $(diff <(echo "$antes") <(foto) | head -5)"
done
# el motor que se instaló, con sus dependencias, se va al desinstalar; lo que ya estaba, no
preparar debian-13; echo "ya-estaba" >"$ESTADO/paquetes"
printf '#!/bin/bash\necho "docker $*" >>"$LOG"; [ -s "$ESTADO/paquetes" ] && grep -qx docker.io "$ESTADO/paquetes" || exit 127\ncase "$1 ${2:-}" in "version "*) echo 27.0.0;; esac; exit 0\n' >"$FALSOS/docker"
tonatiuh instalar --si --instalar-motor --cortafuegos no >"$tmp/s" 2>&1 || { mal "instalar con motor falló"; tail -3 "$tmp/s"; }
grep -n '^apt-get' "$LOG" | head -1 | grep -q 'apt-get update' && bien "apt-get update antes de instalar (las imágenes cloud traen la lista vacía)" || mal "sin apt-get update antes: $(grep '^apt-get' "$LOG" | head -2)"
grep -q '"tipo": "arrastre", "valor": "apt:dep-de-docker.io"' "$RAIZ/instalacion.json" && bien "anota aparte las dependencias que trajo el motor" || mal "dependencias sin anotar: $(grep paquete "$RAIZ/instalacion.json")"
echo "borrar datos" >"$TONATIUH_TTY"; tonatiuh desinstalar --si --borrar-datos >/dev/null 2>&1 || mal "desinstalar con motor falló"
[ "$(cat "$ESTADO/paquetes")" = ya-estaba ] && bien "desinstalar quita el motor y sus dependencias, y deja lo que ya estaba" || mal "paquetes: $(tr '\n' ' ' <"$ESTADO/paquetes")"
grep -q '^apt-get autoremove' "$LOG" && mal "usó autoremove (se lleva huérfanos ajenos)" || bien "sin autoremove global"
# lo de arrastre se quita solo si nada instalado depende de ello; un huérfano ajeno no se toca
preparar debian-13; printf 'ya-estaba\nhuerfano-ajeno\n' >"$ESTADO/paquetes"; echo huerfano-ajeno >"$ESTADO/auto"
printf '#!/bin/bash\necho "docker $*" >>"$LOG"; grep -qx docker.io "$ESTADO/paquetes" 2>/dev/null || exit 127\ncase "$1 ${2:-}" in "version "*) echo 27.0.0;; esac; exit 0\n' >"$FALSOS/docker"
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1 || mal "instalar con motor falló"
echo "algo-del-usuario" >>"$ESTADO/paquetes"; echo dep-de-docker-compose >"$ESTADO/necesarios"
echo "borrar datos" >"$TONATIUH_TTY"; tonatiuh desinstalar --si --borrar-datos >/dev/null 2>&1 || mal "desinstalar falló"
grep -qx huerfano-ajeno "$ESTADO/paquetes" && bien "un huérfano ajeno sobrevive" || mal "se llevó un huérfano ajeno"
grep -qx dep-de-docker-compose "$ESTADO/paquetes" && bien "lo de arrastre que otro paquete necesita se queda" || mal "quitó una dependencia que otro necesita"
! grep -qx dep-de-docker.io "$ESTADO/paquetes" && ! grep -qx docker.io "$ESTADO/paquetes" && bien "lo demás de Tonatiuh se va" || mal "quedó: $(tr '\n' ' ' <"$ESTADO/paquetes")"
# dos de arrastre que solo se recomiendan entre sí (docker-cli y docker-buildx): las recomendaciones no retienen nada
preparar debian-13; : >"$ESTADO/paquetes"
printf '#!/bin/bash\necho "docker $*" >>"$LOG"; grep -qx docker.io "$ESTADO/paquetes" 2>/dev/null || exit 127\ncase "$1 ${2:-}" in "version "*) echo 27.0.0;; esac; exit 0\n' >"$FALSOS/docker"
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1 || mal "instalar falló"
echo "borrar datos" >"$TONATIUH_TTY"; tonatiuh desinstalar --si --borrar-datos >/dev/null 2>&1
! grep -q '^dep-de' "$ESTADO/paquetes" && bien "un ciclo de recomendaciones no retiene nada" || mal "quedaron: $(tr '\n' ' ' <"$ESTADO/paquetes")"
# un ciclo de dependencias DURAS entre dos de arrastre (criu y libcompel1): sin nadie de afuera que los necesite, se van los dos
preparar debian-13; : >"$ESTADO/paquetes"
printf '#!/bin/bash\necho "docker $*" >>"$LOG"; grep -qx docker.io "$ESTADO/paquetes" 2>/dev/null || exit 127\ncase "$1 ${2:-}" in "version "*) echo 27.0.0;; esac; exit 0\n' >"$FALSOS/docker"
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1 || mal "instalar falló"
echo "borrar datos" >"$TONATIUH_TTY"; tonatiuh desinstalar --si --borrar-datos >/dev/null 2>&1
! grep -q '^dep-de' "$ESTADO/paquetes" && bien "un ciclo duro entre los nuestros no retiene nada" || mal "quedaron: $(tr '\n' ' ' <"$ESTADO/paquetes")"
# apt: el motor sin recomendados (así no entran git, perl ni dnsmasq-base), y nada de autoremove de verdad
preparar debian-13; : >"$ESTADO/paquetes"
printf '#!/bin/bash\necho "docker $*" >>"$LOG"; grep -qx docker.io "$ESTADO/paquetes" 2>/dev/null || exit 127\ncase "$1 ${2:-}" in "version "*) echo 27.0.0;; esac; exit 0\n' >"$FALSOS/docker"
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1 || mal "instalar falló"
! grep '^apt-get install' "$LOG" | grep -qv -- '--no-install-recommends' && grep -q '^apt-get install' "$LOG" && bien "apt instala el motor con --no-install-recommends" || mal "apt: $(grep '^apt-get install' "$LOG" | head -2 | tr '\n' ' ')"
echo "borrar datos" >"$TONATIUH_TTY"; tonatiuh desinstalar --si --borrar-datos >/dev/null 2>&1
[ ! -f "$ESTADO/prohibido" ] && bien "decide una simulación de apt, sin autoremove de verdad" || mal "corrió un autoremove de verdad"

# dnf: la llave del repo de Docker que importó la instalación se anota con su id y se va; la de la distro se queda
preparar fedora-45; echo 5.4.0 >"$ESTADO/podman"; printf 'podman\ngpg-pubkey-fed00001-1|Fedora Project\n' >"$ESTADO/rpm"
falso dnf 'echo "dnf $*" >>"$LOG"; case "$1" in install) p=${*: -1}; printf "%s\ndep-de-%s\ngpg-pubkey-d0c0e7a1-5|Docker Release (CE rpm)\ngpg-pubkey-f00d0002-1|Fedora Project\n" "$p" "$p" >>"$ESTADO/rpm";; remove) shift 2; for p in "$@"; do grep -v "^$p\(|\|$\)" "$ESTADO/rpm" >"$ESTADO/r2"; mv "$ESTADO/r2" "$ESTADO/rpm"; done;; esac; exit 0'
echo dep-de-nada >"$ESTADO/necesarios-rpm"
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1 || mal "fedora: instalar falló"
grep -q '"valor": "dnf:gpg-pubkey-d0c0e7a1-5"' "$RAIZ/instalacion.json" && ! grep -q 'gpg-pubkey-f00d0002' "$RAIZ/instalacion.json" &&
  bien "anota la llave del repo de Docker por su id; la de la distro, no" || mal "llaves: $(grep -o 'gpg-pubkey[^"]*' "$RAIZ/instalacion.json" | tr '\n' ' ')"
echo "borrar datos" >"$TONATIUH_TTY"; tonatiuh desinstalar --si --borrar-datos >/dev/null 2>&1
! grep -q '^gpg-pubkey-d0c0e7a1' "$ESTADO/rpm" && grep -q '^gpg-pubkey-fed00001' "$ESTADO/rpm" && grep -q '^gpg-pubkey-f00d0002' "$ESTADO/rpm" &&
  bien "quita la llave de Docker (rpm -e gpg-pubkey-<id>) y deja las de la distro" || mal "rpm: $(tr '\n' ' ' <"$ESTADO/rpm")"
# rpm: lo de arrastre se va salvo lo que algo ajeno necesita (rpm -e --test decide)
preparar fedora-45; echo 5.4.0 >"$ESTADO/podman"; echo podman >"$ESTADO/rpm"
falso dnf 'echo "dnf $*" >>"$LOG"; case "$1" in install) p=${*: -1}; printf "%s\ndep-de-%s\notra-de-%s\n" "$p" "$p" "$p" >>"$ESTADO/rpm";; remove) shift 2; for p in "$@"; do grep -v "^$p\(|\|$\)" "$ESTADO/rpm" >"$ESTADO/r2"; mv "$ESTADO/r2" "$ESTADO/rpm"; done;; esac; exit 0'
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1 || mal "fedora: instalar falló"
echo dep-de-docker-compose >"$ESTADO/necesarios-rpm"
echo "borrar datos" >"$TONATIUH_TTY"; tonatiuh desinstalar --si --borrar-datos >/dev/null 2>&1
grep -qx dep-de-docker-compose "$ESTADO/rpm" && ! grep -qx otra-de-docker-compose "$ESTADO/rpm" && grep -qx podman "$ESTADO/rpm" &&
  bien "rpm: se queda solo lo que algo ajeno necesita; lo demás de arrastre se va; podman, que ya estaba, se queda" || mal "rpm: $(tr '\n' ' ' <"$ESTADO/rpm")"

# el estado que deja el motor al correr se va con él; pero si el motor tiene algo ajeno, el motor se queda
motor() {
  preparar debian-13; echo "ya-estaba" >"$ESTADO/paquetes"
  printf '#!/bin/bash\necho "docker $*" >>"$LOG"; grep -qx docker.io "$ESTADO/paquetes" 2>/dev/null || exit 127\nmkdir -p "$TONATIUH_SISTEMA/var/lib/docker/overlay2" "$TONATIUH_SISTEMA/opt/containerd/bin"\ncase "$1 ${2:-}" in "version "*) [ ! -f "$ESTADO/falla-version" ] || exit 1; echo 27.0.0;;
  "ps "*|"images "*|"volume ls") [ ! -f "$ESTADO/falla-$1" ] || exit 1
  case "$*" in *label=*) ;; "ps -a"*) cat "$ESTADO/ajenos-ps-a" 2>/dev/null;; "ps "*) ;; *) cat "$ESTADO/ajenos-$1" 2>/dev/null;; esac;; esac; exit 0\n' >"$FALSOS/docker"
  tonatiuh instalar --si --instalar-motor --cortafuegos no >"$tmp/s" 2>&1 || { mal "instalar con motor falló"; tail -3 "$tmp/s"; }
}
motor
grep -q "\"tipo\": \"estado\", \"valor\": \"$SIS/var/lib/docker\"" "$RAIZ/instalacion.json" && bien "anota el estado del motor que no existía" || mal "estado del motor sin anotar"
echo "borrar datos" >"$TONATIUH_TTY"; tonatiuh desinstalar --si --borrar-datos >/dev/null 2>&1 || mal "desinstalar falló"
[ ! -e "$SIS/var/lib/docker" ] && [ ! -e "$SIS/opt/containerd" ] && bien "el estado del motor se va con él" || mal "quedó el estado del motor"
# containerd tarda en morir y, mientras vive, recrea su estado: se detiene y deshabilita (con su socket), se espera a que pare
# y se quita el paquete ANTES de borrar el estado
motor; mkdir -p "$SIS/var/lib/containerd"; : >"$LOG"
echo containerd >>"$ESTADO/paquetes"; sed -i '$d' "$RAIZ/instalacion.json"; printf '  {"tipo": "arrastre", "valor": "apt:containerd"},\n]}\n' >>"$RAIZ/instalacion.json"
falso systemctl 'case "$1" in
  stop) for u in "$@"; do case $u in containerd*) echo 3 >"$ESTADO/vivo-containerd";; esac; done;;
  is-active) case "$*" in *containerd*) n=$(cat "$ESTADO/vivo-containerd" 2>/dev/null || echo 0); [ "$n" -gt 0 ] && { echo $((n - 1)) >"$ESTADO/vivo-containerd"; echo active; exit 0; }; exit 3;; esac; exit 3;;
  is-enabled) grep -qx "$3" "$ESTADO/habilitadas" 2>/dev/null;; enable) echo "$3" >>"$ESTADO/habilitadas";;
esac; exit 0'
falso rm 'for x in "$@"; do case $x in */var/lib/containerd) [ "$(cat "$ESTADO/vivo-containerd" 2>/dev/null || echo 0)" -gt 0 ] && { /usr/bin/rm "$@"; mkdir -p "$x"; exit 0; };; esac; done; exec /usr/bin/rm "$@"'
falso sleep 'exit 0'
echo "borrar datos" >"$TONATIUH_TTY"; tonatiuh desinstalar --si --borrar-datos >"$tmp/dd" 2>&1 || mal "desinstalar falló: $(cat "$tmp/dd")"
[ ! -e "$SIS/var/lib/containerd" ] && bien "containerd lento en morir: se espera a que pare y su estado se va" || mal "quedó /var/lib/containerd"
l=$(grep -nE '^systemctl (disable --now|stop) .*containerd' "$LOG" | head -1 | cut -d: -f1); m=$(grep -n '^apt-get purge' "$LOG" | head -1 | cut -d: -f1)
[ -n "$l" ] && [ -n "$m" ] && [ "$l" -lt "$m" ] && grep -q 'containerd.socket' "$LOG" && bien "detiene y deshabilita containerd y su socket antes de quitar los paquetes" || mal "orden: $(grep -E '^(systemctl|apt-get)' "$LOG" | tr '\n' ' ')"
# el demonio del motor recrea su estado mientras su paquete sigue instalado (containerd en Ubuntu): el estado se borra DESPUÉS de los paquetes
motor
falso apt-get 'case "$1" in install) p=${*: -1}; printf "%s\ndep-de-%s\n" "$p" "$p" >>"$ESTADO/paquetes";; purge|remove) shift 2; for p in "$@"; do grep -vx "$p" "$ESTADO/paquetes" >"$ESTADO/p2"; mv "$ESTADO/p2" "$ESTADO/paquetes"; done;; esac; exit 0'
falso rm 'for x in "$@"; do case $x in */var/lib/containerd) grep -qx docker.io "$ESTADO/paquetes" && { /usr/bin/rm "$@"; mkdir -p "$x"; exit 0; };; esac; done; exec /usr/bin/rm "$@"'
mkdir -p "$SIS/var/lib/containerd"
echo "borrar datos" >"$TONATIUH_TTY"; tonatiuh desinstalar --si --borrar-datos >/dev/null 2>&1 || mal "desinstalar falló"
[ ! -e "$SIS/var/lib/containerd" ] && bien "el estado del motor se borra después de quitar sus paquetes (el demonio ya no lo recrea)" || mal "quedó /var/lib/containerd"
motor; echo "ajeno123" >"$ESTADO/ajenos-ps-a"
echo "borrar datos" >"$TONATIUH_TTY"; tonatiuh desinstalar --si --borrar-datos >"$tmp/s" 2>&1 || mal "desinstalar con algo ajeno falló: $(tail -3 "$tmp/s")"
grep -qx docker.io "$ESTADO/paquetes" && [ -d "$SIS/var/lib/docker" ] && grep -q 'El motor se queda' "$tmp/s" &&
  bien "con un contenedor ajeno, el motor y su estado se quedan, y lo dice" || mal "con algo ajeno: $(tr '\n' ' ' <"$ESTADO/paquetes") $(tail -2 "$tmp/s")"
# un contenedor ajeno DETENIDO también cuenta (solo aparece con ps -a)
motor; echo "detenido123" >"$ESTADO/ajenos-ps-a"
echo "borrar datos" >"$TONATIUH_TTY"; tonatiuh desinstalar --si --borrar-datos >"$tmp/s" 2>&1
grep -qx docker.io "$ESTADO/paquetes" && [ -d "$SIS/var/lib/docker" ] && bien "un contenedor ajeno detenido: el motor se queda" || mal "con un ajeno detenido borró el motor"
# si el motor no contesta, no se sabe qué hay: falla cerrado, el motor y su estado se quedan
motor; touch "$ESTADO/falla-ps"
echo "borrar datos" >"$TONATIUH_TTY"; tonatiuh desinstalar --si --borrar-datos >"$tmp/s" 2>&1
grep -qx docker.io "$ESTADO/paquetes" && [ -d "$SIS/var/lib/docker" ] && grep -q 'no contestó' "$tmp/s" &&
  bien "si el motor no contesta, el motor y su estado se quedan, y dice por qué" || mal "con el motor sin contestar: $(tr '\n' ' ' <"$ESTADO/paquetes") $(grep motor "$tmp/s")"
motor; touch "$ESTADO/falla-version"
echo "borrar datos" >"$TONATIUH_TTY"; tonatiuh desinstalar --si --borrar-datos >"$tmp/s" 2>&1
grep -qx docker.io "$ESTADO/paquetes" && [ -d "$SIS/var/lib/docker" ] && grep -q 'El motor se queda' "$tmp/s" &&
  bien "con el demonio caído, el motor y su estado se quedan" || mal "con el demonio caído: $(tr '\n' ' ' <"$ESTADO/paquetes")"
# Fedora: instala con Podman y aparece también un Docker; desinstalar usa el motor con el que se instaló
preparar fedora-45; echo 5.4.0 >"$ESTADO/podman"
tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1 || mal "fedora: instalar falló"
grep -qx 'TONATIUH_MOTOR=podman' "$RAIZ/tonatiuh.env" && bien "anota el motor con que instaló" || mal "sin TONATIUH_MOTOR"
con_docker 27.3.1; : >"$LOG"; echo "borrar datos" >"$TONATIUH_TTY"; tonatiuh desinstalar --si --borrar-datos >/dev/null 2>&1
grep -q '^podman compose .*down' "$LOG" && ! grep -q '^docker compose .*down' "$LOG" && bien "con otro motor a la mano, desinstala con el suyo" || mal "down con: $(grep 'compose .*down' "$LOG")"
# dnf sin dependencias opcionales: docker-compose recomienda un Docker entero
preparar fedora-45; : >"$ESTADO/paquetes"
falso dnf 'echo "$*" >>"$ESTADO/dnf"; exit 0'
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1
grep -q 'install_weak_deps=False' "$ESTADO/dnf" && bien "dnf sin dependencias opcionales (no trae un segundo motor)" || mal "dnf: $(head -2 "$ESTADO/dnf")"
fin "desinstalar completo"
