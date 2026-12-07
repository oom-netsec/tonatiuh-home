#!/bin/bash
# Si Tonatiuh instaló Docker y no tiene nada ajeno, desinstalar lo deja todo como antes sin pedir reinicio: el grupo «docker»
# (solo si no existía), docker0 y las reglas que Docker puso (iptables o nft). Lo que no es de Docker nunca se toca, y si el
# motor se queda, todo eso se queda con él.
source "$(dirname "$0")/comun.sh"
echo "desinstalar: grupo docker y red"
# iptables de mentira: una cadena y sus reglas por tabla en $ESTADO/ipt-<tabla>, como las escribe «iptables -S». Borrar solo por
# número («-D CADENA N»): así se prueba que nadie vuelve a interpretar el texto de una regla
ipt_falso() {
  falso iptables 't=filter; [ "$1" = -t ] && { t=$2; shift 2; }; f="$ESTADO/ipt-$t"
  case "$1" in
    -S) if [ -n "${2:-}" ]; then grep -E -- "^-(P|N) $2( |\$)|^-A $2 " "$f"; else cat "$f" 2>/dev/null; fi ;;
    -D) case "${3:-}" in ""|*[!0-9]*) echo "solo por número en esta prueba" >&2; exit 2;; esac
        awk -v c="-A $2 " -v n="$3" "index(\$0, c) == 1 && ++i == n { next } { print }" "$f" >"$f.n"; mv "$f.n" "$f" ;;
    -F) grep -v -- "^-A $2 " "$f" >"$f.n"; mv "$f.n" "$f" ;;
    -X) grep -q -- "-j $2\( \|$\)" "$f" && { echo "iptables: Too many links." >&2; exit 1; }; grep -vxF -- "-N $2" "$f" >"$f.n"; mv "$f.n" "$f" ;;
    *) ;;
  esac; exit 0'
  # de dockerd: sus cadenas (DOCKER, DOCKER-ISOLATION-STAGE-1, DOCKER-FORWARD), los saltos a ellas y su MASQUERADE de docker0.
  # Del usuario: DOCKER-USER (la cadena que Docker le reserva) con su regla, y una regla suya en FORWARD que nombra docker0.
  # Un comentario con $(…) y comillas: si alguien lo evalúa, crea $ESTADO/evaluado.
  printf '%s\n' '-P INPUT ACCEPT' '-P FORWARD DROP' '-N DOCKER' '-N DOCKER-USER' '-N DOCKER-ISOLATION-STAGE-1' '-N DOCKER-FORWARD' \
    '-A FORWARD -j DOCKER-USER' '-A FORWARD -j DOCKER-ISOLATION-STAGE-1' '-A FORWARD -o docker0 -j DOCKER' \
    "-A FORWARD -m comment --comment \"de docker \$(touch $ESTADO/evaluado) 'x'\" -j DOCKER-FORWARD" \
    '-A FORWARD -i br-ajeno -j ACCEPT' "-A FORWARD -i docker0 -o eth0 -m comment --comment \"mía \$(touch $ESTADO/evaluado) \\\"q\\\"\" -j ACCEPT" \
    '-A DOCKER-USER -s 198.51.100.7/32 -j DROP' '-A DOCKER-USER -j RETURN' '-A DOCKER-ISOLATION-STAGE-1 -i docker0 ! -o docker0 -j DROP' \
    '-A DOCKER-FORWARD -o docker0 -j DOCKER' >"$ESTADO/ipt-filter"
  printf '%s\n' '-P PREROUTING ACCEPT' '-P OUTPUT ACCEPT' '-P POSTROUTING ACCEPT' '-N DOCKER' '-A PREROUTING -m addrtype --dst-type LOCAL -j DOCKER' \
    '-A POSTROUTING -s 198.51.100.0/24 ! -o docker0 -j MASQUERADE' '-A POSTROUTING -s 192.0.2.0/24 -j MASQUERADE' >"$ESTADO/ipt-nat"
  cp "$ESTADO/ipt-filter" "$ESTADO/ipt-filter.antes"
  falso ip 'case "$1 ${2:-} ${3:-}" in "link show "*) grep -qx "$3" "$ESTADO/enlaces" 2>/dev/null;; "link delete "*) grep -vx "$3" "$ESTADO/enlaces" >"$ESTADO/e2"; mv "$ESTADO/e2" "$ESTADO/enlaces";; *) exit 1;; esac'
  printf '%s\n' docker0 eth0 >"$ESTADO/enlaces"
}
falso_groupdel() { falso groupdel 'grep -v "^$1:" "$TONATIUH_SISTEMA/etc/group" >"$ESTADO/g2"; cat "$ESTADO/g2" >"$TONATIUH_SISTEMA/etc/group"'; }
# Debian 13 sin motor: apt instala Docker, cuyo paquete crea el grupo
con_motor_nuevo() {
  preparar debian-13; : >"$ESTADO/paquetes"; printf 'root:x:0:\nusers:x:100:\n' >"$SIS/etc/group"
  falso apt-get 'case "$1" in install) p=${*: -1}; echo "$p" >>"$ESTADO/paquetes"; [ "$p" = docker.io ] && { echo 27.3.1 >"$ESTADO/docker"; grep -q "^docker:" "$TONATIUH_SISTEMA/etc/group" || echo "docker:x:999:" >>"$TONATIUH_SISTEMA/etc/group"; };; purge) shift 2; for p in "$@"; do grep -vx "$p" "$ESTADO/paquetes" >"$ESTADO/p2"; mv "$ESTADO/p2" "$ESTADO/paquetes"; done;; esac; exit 0'
  falso sleep 'exit 0'; falso_groupdel; ipt_falso
}
desinstalar() { echo "borrar datos" >"$TONATIUH_TTY"; tonatiuh desinstalar --si --borrar-datos >"$tmp/d" 2>&1 || mal "desinstalar falló: $(sed -n '$p' "$tmp/d")"; }

con_motor_nuevo
tonatiuh instalar --si --instalar-motor --cortafuegos no >"$tmp/s" 2>&1 || mal "instalar: $(sed -n '$p' "$tmp/s")"
grep -q '"tipo": "grupo", "valor": "docker"' "$RAIZ/instalacion.json" && bien "el grupo docker que no existía queda anotado" || mal "sin anotar el grupo"
desinstalar
! grep -q '^docker:' "$SIS/etc/group" && grep -q '^users:' "$SIS/etc/group" && bien "se va el grupo docker; los demás se quedan" || mal "grupos: $(cat "$SIS/etc/group" | tr '\n' ' ')"
[ "$(cat "$ESTADO/enlaces")" = eth0 ] && bien "se va docker0; eth0 se queda" || mal "enlaces: $(cat "$ESTADO/enlaces" | tr '\n' ' ')"
sin_usuario() { grep -v -e DOCKER-USER "$@"; }
if sin_usuario "$ESTADO/ipt-filter" "$ESTADO/ipt-nat" | grep -qE 'DOCKER|! -o docker0 -j MASQUERADE'; then mal "quedan reglas de dockerd: $(sin_usuario -h "$ESTADO/ipt-filter" "$ESTADO/ipt-nat" | grep -E 'DOCKER|MASQUERADE' | tr '\n' ' ')"; else bien "sin las cadenas de dockerd, sus saltos ni su MASQUERADE"; fi
[ "$(grep DOCKER-USER "$ESTADO/ipt-filter")" = "$(grep DOCKER-USER "$ESTADO/ipt-filter.antes")" ] && bien "DOCKER-USER (del usuario) queda intacta, con su regla y su salto" || mal "tocó DOCKER-USER: $(grep DOCKER-USER "$ESTADO/ipt-filter" | tr '\n' ' ')"
grep -qF -- '-A FORWARD -i docker0 -o eth0 -m comment --comment "mía' "$ESTADO/ipt-filter" && bien "una regla del usuario que nombra docker0 se queda" || mal "quitó la regla del usuario con docker0"
[ ! -e "$ESTADO/evaluado" ] && bien "el texto de las reglas nunca se evalúa (comentario con \$(…) y comillas)" || mal "se evaluó el texto de una regla"
grep -qxF -- '-A FORWARD -i br-ajeno -j ACCEPT' "$ESTADO/ipt-filter" && grep -qxF -- '-A POSTROUTING -s 192.0.2.0/24 -j MASQUERADE' "$ESTADO/ipt-nat" &&
  grep -qxF -- '-P FORWARD DROP' "$ESTADO/ipt-filter" && bien "las reglas ajenas y las políticas se quedan" || mal "tocó reglas ajenas"
! grep -q 'reinici' "$tmp/d" && bien "no pide reiniciar" || mal "pide reiniciar: $(grep reinici "$tmp/d")"

# el grupo ya existía: ni se anota ni se quita
con_motor_nuevo; echo "docker:x:500:alguien" >>"$SIS/etc/group"
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1
! grep -q '"tipo": "grupo"' "$RAIZ/instalacion.json" && bien "el grupo que ya estaba no se anota" || mal "anotó un grupo ajeno"
desinstalar
grep -qx 'docker:x:500:alguien' "$SIS/etc/group" && bien "el grupo que ya estaba se queda" || mal "quitó un grupo ajeno"

# el motor tiene algo ajeno: se queda, y con él su grupo, docker0 y sus reglas
con_motor_nuevo
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1
antes_red=$(cat "$ESTADO/enlaces" "$ESTADO/ipt-filter" "$ESTADO/ipt-nat")
falso docker 'case "$1 ${2:-}" in "version "*) cat "$ESTADO/docker";; "compose version") echo v2;; "ps -a"*) case "$*" in *label*) ;; *) echo ajeno1;; esac;; esac; exit 0'
tonatiuh desinstalar --si >"$tmp/d" 2>&1 || mal "desinstalar falló: $(sed -n '$p' "$tmp/d")"   # sin --borrar-datos: el motor sigue anotado
grep -q '^docker:' "$SIS/etc/group" && [ "$(cat "$ESTADO/enlaces" "$ESTADO/ipt-filter" "$ESTADO/ipt-nat")" = "$antes_red" ] &&
  bien "motor con algo ajeno: grupo, docker0 y reglas se quedan" || mal "tocó lo del motor que se queda"
grep -q '"tipo": "grupo", "valor": "docker"' "$RAIZ/instalacion.json" && bien "el grupo sigue anotado con el motor" || mal "el grupo se perdió del manifiesto"
fin "desinstalar: grupo docker y red"
