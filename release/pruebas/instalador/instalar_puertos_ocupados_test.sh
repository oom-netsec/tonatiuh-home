#!/bin/bash
# 80 o 443 ocupados: el plan lo dice antes de tocar nada, sugiere otros, y no deja nada a medias. Con otros puertos libres, sigue.
source "$(dirname "$0")/comun.sh"
echo "puertos ocupados"
escucha() { # puerto: alguien escucha en él (formato de /proc/net/tcp)
  printf '  0: 00000000:%04X 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 1 1 0 100 0 0 10 0\n' "$1" >>"$SIS/proc/net/${2:-tcp}"
}
for caso in "443 tcp" "80 tcp" "443 tcp6"; do
  preparar debian-13; con_docker; escucha $caso; antes=$(foto)
  if s=$(tonatiuh instalar --si 2>&1); then mal "puerto ${caso% *} ($caso) ocupado: debía no instalar"
  else grep -q "el puerto ${caso% *} ya está ocupado: usa --puerto-https 8443 --puerto-http 8080" <<<"$s" && bien "$caso ocupado: lo dice y sugiere otros" || mal "$caso: $s"; fi
  grep -q 'No se tocó nada' <<<"$s" && [ "$(foto)" = "$antes" ] && [ -z "$(mutantes)" ] && bien "$caso: nada a medias" || mal "$caso: tocó algo"
done
preparar debian-13; con_docker; escucha 443; escucha 80
if tonatiuh instalar --si --puerto-https 8443 --puerto-http 8080 >"$tmp/s" 2>&1; then
  grep -q '^PUERTO_HTTPS=8443$' "$RAIZ/tonatiuh.env" && grep -q '^DOS_PUNTOS_HTTPS=:8443$' "$RAIZ/tonatiuh.env" && bien "con 8443 y 8080 instala" || mal "tonatiuh.env sin los puertos"
  grep -q 'https://192.0.2.10:8443' "$tmp/s" && bien "y da la dirección con el puerto" || mal "dirección: $(tail -3 "$tmp/s")"
else mal "con otros puertos debía instalar"; cat "$tmp/s"; fi
fin "puertos ocupados"
