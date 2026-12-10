#!/bin/bash
# Un motor recién instalado tarda en contestar (Alpine: OpenRC arranca dockerd y vuelve antes de que esté listo):
# el instalador espera a que conteste en vez de rendirse a la primera.
source "$(dirname "$0")/common.sh"
echo "motor lento"
preparar alpine-3.23; rm -rf "$SIS/run/systemd"; : >"$ESTADO/paquetes"
# docker existe tras instalarlo, pero su demonio contesta solo a partir de la tercera pregunta
printf '#!/bin/bash\necho "docker $*" >>"$LOG"; grep -qx docker "$ESTADO/paquetes" 2>/dev/null || exit 127\ncase "$1 ${2:-}" in "version "*) n=$(( $(cat "$ESTADO/v" 2>/dev/null || echo 0) + 1 )); echo $n >"$ESTADO/v"; [ $n -ge 3 ] || exit 1; echo 27.0.0;; esac; exit 0\n' >"$FALSOS/docker"
falso apk 'case "$1" in add) echo "$2" >>"$ESTADO/paquetes";; info) cat "$ESTADO/paquetes";; esac; exit 0'
falso sleep 'exit 0'
if tonatiuh instalar --si --instalar-motor --cortafuegos no >"$tmp/s" 2>&1; then bien "espera al demonio y sigue"; else mal "se rindió: $(grep tonatiuh: "$tmp/s")"; fi
fin "motor lento"
