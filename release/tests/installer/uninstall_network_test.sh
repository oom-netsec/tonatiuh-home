#!/bin/bash
# Si Tonatiuh instaló Docker y no tiene nada ajeno, desinstalar lo deja todo como antes sin pedir reinicio: el grupo «docker»
# (solo si no existía), docker0 y las reglas que Docker puso (iptables o nft). Lo que no es de Docker nunca se toca, y si el
# motor se queda, todo eso se queda con él.
source "$(dirname "$0")/common.sh"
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
    -P) sed "s/^-P $2 .*/-P $2 $3/" "$f" >"$f.n"; mv "$f.n" "$f" ;;
    -X) grep -q -- "-j $2\( \|$\)" "$f" && { echo "iptables: Too many links." >&2; exit 1; }; grep -vxF -- "-N $2" "$f" >"$f.n"; mv "$f.n" "$f" ;;
    *) ;;
  esac; exit 0'
  # de dockerd: sus cadenas (DOCKER, DOCKER-ISOLATION-STAGE-1, DOCKER-FORWARD), los saltos a ellas y su MASQUERADE de docker0.
  # Del usuario: DOCKER-USER (la cadena que Docker le reserva) con su regla, y una regla suya en FORWARD que nombra docker0.
  # Un comentario con $(…) y comillas: si alguien lo evalúa, crea $ESTADO/evaluado.
  # antes de Docker: solo las políticas (FORWARD en $POL_ANTES, ACCEPT si no se dice); lo de Docker lo pone apt al instalar docker.io
  printf '%s\n' '-P INPUT ACCEPT' "-P FORWARD ${POL_ANTES:-ACCEPT}" '-P OUTPUT ACCEPT' >"$ESTADO/ipt-filter"
  printf '%s\n' '-P PREROUTING ACCEPT' '-P OUTPUT ACCEPT' '-P POSTROUTING ACCEPT' >"$ESTADO/ipt-nat"
  # lo que deja dockerd: FORWARD en DROP, sus cadenas, sus saltos, sus 3 ACCEPT de docker0 y su MASQUERADE; y 3 reglas del
  # usuario que se les parecen (otro comentario, otra interfaz, otro destino), que se quedan
  printf '%s\n' '-P INPUT ACCEPT' '-P FORWARD DROP' '-P OUTPUT ACCEPT' '-N DOCKER' '-N DOCKER-USER' '-N DOCKER-ISOLATION-STAGE-1' '-N DOCKER-FORWARD' \
    '-A FORWARD -o docker0 -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT' '-A FORWARD -i docker0 ! -o docker0 -j ACCEPT' '-A FORWARD -i docker0 -o docker0 -j ACCEPT' \
    '-A FORWARD -o docker0 -m conntrack --ctstate RELATED,ESTABLISHED -m comment --comment mia -j ACCEPT' '-A FORWARD -i docker1 ! -o docker1 -j ACCEPT' '-A FORWARD -i docker0 -o docker0 -j DROP' \
    '-A FORWARD -j DOCKER-USER' '-A FORWARD -j DOCKER-ISOLATION-STAGE-1' '-A FORWARD -o docker0 -j DOCKER' \
    "-A FORWARD -m comment --comment \"de docker \$(touch $ESTADO/evaluado) 'x'\" -j DOCKER-FORWARD" \
    '-A FORWARD -i br-ajeno -j ACCEPT' "-A FORWARD -i docker0 -o eth0 -m comment --comment \"mía \$(touch $ESTADO/evaluado) \\\"q\\\"\" -j ACCEPT" \
    '-A DOCKER-USER -s 198.51.100.7/32 -j DROP' '-A DOCKER-USER -j RETURN' '-A DOCKER-ISOLATION-STAGE-1 -i docker0 ! -o docker0 -j DROP' \
    '-A DOCKER-FORWARD -o docker0 -j DOCKER' >"$ESTADO/ipt-filter.docker"
  printf '%s\n' '-P PREROUTING ACCEPT' '-P OUTPUT ACCEPT' '-P POSTROUTING ACCEPT' '-N DOCKER' '-A PREROUTING -m addrtype --dst-type LOCAL -j DOCKER' \
    '-A POSTROUTING -s 198.51.100.0/24 ! -o docker0 -j MASQUERADE' '-A POSTROUTING -s 192.0.2.0/24 -j MASQUERADE' >"$ESTADO/ipt-nat.docker"
  cp "$ESTADO/ipt-filter.docker" "$ESTADO/ipt-filter.antes"
  falso ip 'case "$1 ${2:-} ${3:-}" in "link show "*) grep -qx "$3" "$ESTADO/enlaces" 2>/dev/null;; "link delete "*) grep -vx "$3" "$ESTADO/enlaces" >"$ESTADO/e2"; mv "$ESTADO/e2" "$ESTADO/enlaces";; *) exit 1;; esac'
  printf '%s\n' docker0 eth0 >"$ESTADO/enlaces"
}
falso_groupdel() { falso groupdel 'grep -v "^$1:" "$TONATIUH_SISTEMA/etc/group" >"$ESTADO/g2"; cat "$ESTADO/g2" >"$TONATIUH_SISTEMA/etc/group"'; }
# Debian 13 sin motor: apt instala Docker, cuyo paquete crea el grupo
con_motor_nuevo() {
  preparar debian-13; : >"$ESTADO/paquetes"; printf 'root:x:0:\nusers:x:100:\n' >"$SIS/etc/group"
  falso apt-get 'case "$1" in install) p=${*: -1}; echo "$p" >>"$ESTADO/paquetes"; [ "$p" = docker.io ] && { echo 27.3.1 >"$ESTADO/docker"; cp "$ESTADO/ipt-filter.docker" "$ESTADO/ipt-filter"; cp "$ESTADO/ipt-nat.docker" "$ESTADO/ipt-nat"; grep -q "^docker:" "$TONATIUH_SISTEMA/etc/group" || echo "docker:x:999:" >>"$TONATIUH_SISTEMA/etc/group"; };; purge) shift 2; for p in "$@"; do grep -vx "$p" "$ESTADO/paquetes" >"$ESTADO/p2"; mv "$ESTADO/p2" "$ESTADO/paquetes"; done;; esac; exit 0'
  falso sleep 'exit 0'; falso_groupdel; ipt_falso
}
desinstalar() { echo "borrar datos" >"$TONATIUH_TTY"; tonatiuh desinstalar --si --borrar-datos >"$tmp/d" 2>&1 || mal "desinstalar falló: $(sed -n '$p' "$tmp/d")"; }

con_motor_nuevo
tonatiuh instalar --si --instalar-motor --cortafuegos no >"$tmp/s" 2>&1 || mal "instalar: $(sed -n '$p' "$tmp/s")"
grep -q '"tipo": "grupo", "valor": "docker"' "$RAIZ/instalacion.json" && bien "el grupo docker que no existía queda anotado" || mal "sin anotar el grupo"
cp "$RAIZ/instalacion.json" "$tmp/manifiesto"
desinstalar
! grep -q '^docker:' "$SIS/etc/group" && grep -q '^users:' "$SIS/etc/group" && bien "se va el grupo docker; los demás se quedan" || mal "grupos: $(cat "$SIS/etc/group" | tr '\n' ' ')"
[ "$(cat "$ESTADO/enlaces")" = eth0 ] && bien "se va docker0; eth0 se queda" || mal "enlaces: $(cat "$ESTADO/enlaces" | tr '\n' ' ')"
sin_usuario() { grep -v -e DOCKER-USER "$@"; }
if sin_usuario "$ESTADO/ipt-filter" "$ESTADO/ipt-nat" | grep -qE 'DOCKER|! -o docker0 -j MASQUERADE'; then mal "quedan reglas de dockerd: $(sin_usuario -h "$ESTADO/ipt-filter" "$ESTADO/ipt-nat" | grep -E 'DOCKER|MASQUERADE' | tr '\n' ' ')"; else bien "sin las cadenas de dockerd, sus saltos ni su MASQUERADE"; fi
[ "$(grep DOCKER-USER "$ESTADO/ipt-filter")" = "$(grep DOCKER-USER "$ESTADO/ipt-filter.antes")" ] && bien "DOCKER-USER (del usuario) queda intacta, con su regla y su salto" || mal "tocó DOCKER-USER: $(grep DOCKER-USER "$ESTADO/ipt-filter" | tr '\n' ' ')"
grep -qF -- '-A FORWARD -i docker0 -o eth0 -m comment --comment "mía' "$ESTADO/ipt-filter" && bien "una regla del usuario que nombra docker0 se queda" || mal "quitó la regla del usuario con docker0"
[ ! -e "$ESTADO/evaluado" ] && bien "el texto de las reglas nunca se evalúa (comentario con \$(…) y comillas)" || mal "se evaluó el texto de una regla"
grep -qxF -- '-A FORWARD -i br-ajeno -j ACCEPT' "$ESTADO/ipt-filter" && grep -qxF -- '-A POSTROUTING -s 192.0.2.0/24 -j MASQUERADE' "$ESTADO/ipt-nat" &&
  grep -qxF -- '-P INPUT ACCEPT' "$ESTADO/ipt-filter" && bien "las reglas ajenas y las otras políticas se quedan" || mal "tocó reglas ajenas"
! grep -qE -- '^-A FORWARD (-o docker0 -m conntrack --ctstate RELATED,ESTABLISHED|-i docker0 ! -o docker0|-i docker0 -o docker0) -j ACCEPT$' "$ESTADO/ipt-filter" &&
  bien "se van los 3 ACCEPT exactos de dockerd para docker0" || mal "quedan ACCEPT de dockerd: $(grep -E 'docker0.*-j ACCEPT$' "$ESTADO/ipt-filter" | tr '\n' ' ')"
for x in '-A FORWARD -o docker0 -m conntrack --ctstate RELATED,ESTABLISHED -m comment --comment mia -j ACCEPT' '-A FORWARD -i docker1 ! -o docker1 -j ACCEPT' '-A FORWARD -i docker0 -o docker0 -j DROP'; do
  grep -qxF -- "$x" "$ESTADO/ipt-filter" && bien "parecida pero del usuario, se queda: ${x#-A FORWARD }" || mal "quitó una regla del usuario: $x"
done
grep -q '"tipo": "politica", "valor": "iptables:FORWARD:ACCEPT"' "$tmp/manifiesto" && bien "la política de FORWARD de antes del motor queda anotada" || mal "sin anotar la política"
grep -qxF -- '-P FORWARD ACCEPT' "$ESTADO/ipt-filter" && bien "FORWARD vuelve a ACCEPT, como estaba antes de Docker" || mal "FORWARD: $(grep '^-P FORWARD' "$ESTADO/ipt-filter")"
! grep -q 'reinici' "$tmp/d" && bien "no pide reiniciar" || mal "pide reiniciar: $(grep reinici "$tmp/d")"

# DOCKER-USER solo con el «-j RETURN» que pone Docker: es suya, se va con su salto
con_motor_nuevo; grep -v -- '-A DOCKER-USER -s ' "$ESTADO/ipt-filter.docker" >"$ESTADO/f"; mv "$ESTADO/f" "$ESTADO/ipt-filter.docker"
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1; desinstalar
! grep -q DOCKER-USER "$ESTADO/ipt-filter" && bien "DOCKER-USER con solo -j RETURN se va, con su salto" || mal "quedó DOCKER-USER: $(grep DOCKER-USER "$ESTADO/ipt-filter" | tr '\n' ' ')"
# FORWARD ya estaba en DROP antes de Docker (la puso el usuario): se queda en DROP
POL_ANTES=DROP; con_motor_nuevo; POL_ANTES=
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1; desinstalar
grep -qxF -- '-P FORWARD DROP' "$ESTADO/ipt-filter" && bien "FORWARD que ya estaba en DROP se queda en DROP" || mal "cambió la política del usuario: $(grep '^-P FORWARD' "$ESTADO/ipt-filter")"
# el usuario la cambió después de instalar (a ACCEPT y luego a su gusto): si hoy no está en DROP, no se toca
con_motor_nuevo
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1
sed -i 's/^-P FORWARD .*/-P FORWARD ACCEPT/' "$ESTADO/ipt-filter"; : >"$LOG"; desinstalar
! grep -q '^iptables -P' "$LOG" && bien "si hoy no está en DROP, la política no se toca" || mal "tocó la política: $(grep '^iptables -P' "$LOG")"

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
