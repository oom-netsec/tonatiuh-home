#!/bin/bash
# Revisa una imagen de SD ya armada, montada de solo lectura: trae el paquete de Tonatiuh de su versión, la unidad de primer arranque
# (habilitada) y su guion (el motor no: lo instala el primer arranque), y nada de la casa ni secretos: el guardián con la lista negra sobre
# lo que podría traerlos (lo nuestro, etc, boot, root, home y lo de cloud-init) y ninguna llave privada ni llave SSH de host
# (una imagen compartida no puede traer llaves: serían las mismas en todas las Pi).
# Además, el paquete que lleva la imagen tiene que ser el sellado por un ensayo (su suma en un release/salida/ensayado-*), y el de la
# imagen, igual a ese paquete. El guardián que no llega a correr (sale ≥2) es rojo.
# Uso: TONATIUH_BLOCKLIST=<archivo> revisar.sh <…-raspberrypi-arm64.img.xz> <tonatiuh-<versión>.tar.gz sellado>   (sudo: loop y montar)
# Solo en las pruebas (con TONATIUH_PRUEBA=1): TONATIUH_SELLOS=<carpeta> en lugar de release/salida.
set -uo pipefail
export LC_ALL=C
aqui=$(cd "$(dirname "$0")" && pwd); raiz=$(cd "$aqui/../.." && pwd)
xzimg=$(readlink -f "${1:?uso: revisar.sh <imagen .img.xz> <paquete sellado>}"); paquete=$(readlink -f "${2:?uso: revisar.sh <imagen .img.xz> <paquete sellado>}")
sellos=$raiz/release/salida; [ "${TONATIUH_PRUEBA:-}" != 1 ] || sellos=${TONATIUH_SELLOS:-$sellos}
v=$(basename "$xzimg" | sed -n 's/^tonatiuh-\(.*\)-raspberrypi-arm64\.img\.xz$/\1/p'); [ -n "$v" ] || { echo "nombre de imagen inesperado" >&2; exit 2; }
T=$(mktemp -d "$HOME/.cache/tonatiuh-producto/tmp/revisar-sd.XXXXXX"); M=$T/raiz; mkdir -p "$M"; loop=; fallos=0
limpiar() { for m in "$M/boot/firmware" "$M"; do mountpoint -q "$m" && sudo umount -l "$m"; done; [ -n "$loop" ] && sudo losetup -d "$loop"; rm -rf "$T"; }
trap limpiar EXIT
bien() { echo "  ✓ $1"; }; mal() { echo "  ✗ $1"; fallos=$((fallos + 1)); }
echo "imagen de SD $v"
suma=$(sha256sum "$paquete" | cut -d' ' -f1)
grep -qsx "paquete $suma $(basename "$paquete")" "$sellos"/ensayado-* && bien "el paquete es uno sellado por un ensayo" || mal "el paquete no es uno sellado por un ensayo (su suma no está en ningún ensayado-*)"
(cd "$(dirname "$xzimg")" && sha256sum -c "$(basename "$xzimg").sha256" >/dev/null 2>&1) && bien "su .sha256 coincide" || mal "su .sha256 no coincide o falta"
xz -dc "$xzimg" >"$T/imagen.img"
loop=$(sudo losetup -rfP --show "$T/imagen.img")
[[ $loop =~ ^/dev/loop[0-9]+$ ]] || { echo "loop inesperado: $loop" >&2; exit 2; }
sudo mount -o ro "${loop}p2" "$M" && sudo mount -o ro "${loop}p1" "$M/boot/firmware" || { echo "no se pudo montar la imagen" >&2; exit 2; }

grep -qx "version=$v" "$M/opt/tonatiuh-paquete/$v/version.txt" 2>/dev/null && [ -s "$M/opt/tonatiuh-paquete/$v/tonatiuh-imagenes-$v.tar" ] &&
  bien "el paquete $v, con sus imágenes" || mal "sin el paquete $v completo"
[ -f "$M/etc/systemd/system/tonatiuh-primer-arranque.service" ] && [ -L "$M/etc/systemd/system/multi-user.target.wants/tonatiuh-primer-arranque.service" ] &&
  cmp -s "$aqui/tonatiuh-primer-arranque.service" "$M/etc/systemd/system/tonatiuh-primer-arranque.service" && bien "la unidad de primer arranque, habilitada" || mal "sin la unidad de primer arranque habilitada"
cmp -s "$aqui/primer-arranque.sh" "$M/usr/local/lib/tonatiuh/primer-arranque.sh" && bien "su guion" || mal "sin el guion de primer arranque"
cmp -s "$aqui/tonatiuh-nota.service" "$M/etc/systemd/system/tonatiuh-nota.service" && cmp -s "$aqui/tonatiuh-nota.timer" "$M/etc/systemd/system/tonatiuh-nota.timer" &&
  bien "la unidad y el temporizador de la nota" || mal "sin tonatiuh-nota.service o .timer"
mkdir -p "$T/sellado"; tar -xzf "$paquete" -C "$T/sellado" --no-same-owner
diff -r "$T/sellado/$v" "$M/opt/tonatiuh-paquete/$v" >/dev/null 2>&1 && bien "el paquete de la imagen es igual al sellado" || mal "el paquete de la imagen no es igual al sellado"
[ ! -e "$M/opt/tonatiuh" ] && bien "Tonatiuh sin instalar (lo instala el primer arranque)" || mal "ya trae /opt/tonatiuh"

# ninguna llave: ni SSH de host ni privadas en lo que no es de un paquete del sistema
hay=; for k in "$M"/etc/ssh/ssh_host_*key; do [ -e "$k" ] && hay=1; done
[ -z "$hay" ] && bien "sin llaves SSH de host (cada Pi hace las suyas)" || mal "trae llaves SSH de host"
privadas=$(sudo grep -rlE -- '-----BEGIN ([A-Z]+ )?PRIVATE KEY-----' "$M/etc" "$M/root" "$M/home" "$M/opt" "$M/usr/local" "$M/boot/firmware" "$M/var/lib/cloud" 2>/dev/null | sed "s|^$M||")
[ -z "$privadas" ] && bien "sin llaves privadas" || mal "llaves privadas: $(tr '\n' ' ' <<<"$privadas")"

# nada de la casa: el guardián, con la lista negra, sobre lo que podría traerlo; cuentan la lista negra y gitleaks
a=$T/arbol; mkdir -p "$a"
for d in opt/tonatiuh-paquete usr/local/lib/tonatiuh etc boot/firmware root home var/lib/cloud; do
  [ -e "$M/$d" ] && (cd "$M" && sudo cp -a --parents "$d" "$a") 2>/dev/null   # relativo: sin la ruta del montaje
done
sudo chown -R "$(id -u):$(id -g)" "$a"; chmod -R u+rwX "$a"
# las SBOM, aplanadas y sin el catálogo de zonas de tzdata (usr/share/zoneinfo/): lo demás de ellas se revisa entero
while IFS= read -r -d '' j; do python3 -I "$aqui/sbom-para-guardian.py" "$j" >"${j%.json}.txt" && rm "$j" || mal "no se pudo leer la SBOM ${j#"$a"/}"; done < <(find "$a" -name '*.spdx.json' -print0)
TONATIUH_BLOCKLIST=${TONATIUH_BLOCKLIST:-${TONATIUH_LISTA_NEGRA:-}}   # 0.4: the Spanish name is an alias until 1.0
negra=(); [ -n "$TONATIUH_BLOCKLIST" ] && negra=(--lista-negra "$TONATIUH_BLOCKLIST")
[ ${#negra[@]} -gt 0 ] || mal "without TONATIUH_BLOCKLIST the blocklist cannot be checked"
"$raiz/release/guardian/guardian.sh" "${negra[@]}" --arbol "$a" >"$T/guardian" 2>&1; g=$?
casa=$(grep -E ':(lista-negra[a-z0-9-]*|gitleaks-[A-Za-z0-9-]+)$' "$T/guardian" | sed "s|$a||")
if [ "$g" -ge 2 ]; then mal "el guardián no corrió (salió $g): $(head -1 "$T/guardian")"
elif [ -z "$casa" ]; then bien "nada de la casa ni secretos (guardián con la lista negra)"
else mal "el guardián encontró: $(head -5 <<<"$casa" | tr '\n' ' ')"; fi

"$raiz/release/limpio.sh" "$a" >"$T/limpio" 2>&1 && bien "nada de la laptop que la armó ni rutas de construcción" || mal "trae algo de la laptop: $(head -3 "$T/limpio" | tr '\n' ' ')"

echo; [ "$fallos" = 0 ] && echo "imagen de SD: todo verde" || echo "imagen de SD: $fallos rojos"; exit "$fallos"
