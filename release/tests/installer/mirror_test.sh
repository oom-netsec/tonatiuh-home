#!/bin/bash
# Un espejo de la distro a medio sincronizar («Hash Sum mismatch», un 5xx) falla a ratos, también para un usuario de verdad: el
# instalador reintenta el refresco de índices y cada instalación de paquete hasta 3 veces, con una espera corta. Si sigue
# fallando, se detiene con un mensaje claro y, si falló al refrescar, sin haber tocado nada.
source "$(dirname "$0")/common.sh"
echo "espejo que falla"
# apt-get de mentira: «update» falla las primeras $ESTADO/fallas veces (como un espejo a medio sincronizar); install instala
apt_espejo() {
  : >"$ESTADO/paquetes"; echo "$1" >"$ESTADO/fallas"; falso sleep 'exit 0'
  falso apt-get 'case "$1" in
    update) n=$(cat "$ESTADO/fallas"); if [ "$n" -gt 0 ]; then echo $((n - 1)) >"$ESTADO/fallas"; echo "E: Failed to fetch http://espejo.invalid/dists/x  Hash Sum mismatch" >&2; exit 100; fi ;;
    install) p=${*: -1}; echo "$p" >>"$ESTADO/paquetes"; [ "$p" = docker.io ] && echo 27.3.1 >"$ESTADO/docker" ;;
  esac; exit 0'
}
preparar debian-13; apt_espejo 2
tonatiuh instalar --si --instalar-motor --cortafuegos no >"$tmp/s" 2>&1 && grep -q '^Listo:' "$tmp/s" && bien "dos fallas del espejo y luego bien: instala" || mal "no se recuperó: $(sed -n '$p' "$tmp/s")"
[ "$(grep -c '^apt-get update' "$LOG")" = 3 ] && bien "refrescó 3 veces" || mal "refrescó $(grep -c '^apt-get update' "$LOG") veces"
grep -q '^sleep ' "$LOG" && bien "espera entre intentos" || mal "no esperó entre intentos"

preparar debian-13; apt_espejo 99; antes=$(foto)
if tonatiuh instalar --si --instalar-motor --cortafuegos no >"$tmp/s" 2>&1; then mal "con el espejo caído debía no instalar"; else
  grep -q 'el espejo de tu distro falló' "$tmp/s" && grep -q 'vuelve a intentar en unos minutos' "$tmp/s" && bien "se detiene con un mensaje claro" || mal "mensaje: $(grep tonatiuh: "$tmp/s")"; fi
[ "$(grep -c '^apt-get update' "$LOG")" = 3 ] && bien "y no más de 3 intentos" || mal "intentó $(grep -c '^apt-get update' "$LOG") veces"
[ "$(foto)" = "$antes" ] && [ ! -e "$RAIZ" ] && bien "sin dejar nada a medias: no tocó el sistema" || mal "dejó algo: $(diff <(echo "$antes") <(foto) | head -3)"

# dnf (Fedora): la instalación de un paquete falla una vez y luego sí
preparar fedora-45; : >"$ESTADO/rpm"; echo 1 >"$ESTADO/fallas"; falso sleep 'exit 0'
falso dnf 'p=${*: -1}; n=$(cat "$ESTADO/fallas"); if [ "$n" -gt 0 ]; then echo 0 >"$ESTADO/fallas"; echo "Error: Failed to download metadata for repo" >&2; exit 1; fi
  echo "$p" >>"$ESTADO/rpm"; [ "$p" = podman ] && echo 5.4.0 >"$ESTADO/podman"; exit 0'
tonatiuh instalar --si --instalar-motor --cortafuegos no >"$tmp/s" 2>&1 && grep -q '^Listo:' "$tmp/s" && bien "dnf: una falla del espejo y luego bien" || mal "dnf no se recuperó: $(sed -n '$p' "$tmp/s")"
fin "espejo que falla"
