#!/bin/bash
# ensayar.sh deja, junto al sello, el paquete que probó y su .sha256 (el clon temporal se borra al salir: sin esto, lo probado se
# perdía). Con un repo de mentira: CI, construir y matriz falsos; solo se prueba lo que ensayar.sh hace con sus resultados.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT; mal=0
r=$tmp/repo; mkdir -p "$r/release/ci" "$r/release/matriz" "$tmp/bin"
cp "$R/release/ensayar.sh" "$R/release/entorno.sh" "$r/release/"; echo 9.9.9 >"$r/release/version"
printf '#!/bin/sh\nexit 0\n' >"$r/release/ci/todo.sh"; printf '#!/bin/sh\nexit 0\n' >"$r/release/matriz/matriz.sh"
cat >"$r/release/construir.sh" <<'C'
#!/bin/sh
mkdir -p release/salida && echo paquete >release/salida/tonatiuh-9.9.9.tar.gz && (cd release/salida && sha256sum tonatiuh-9.9.9.tar.gz >tonatiuh-9.9.9.tar.gz.sha256)
C
chmod +x "$r"/release/*.sh "$r"/release/ci/*.sh "$r"/release/matriz/*.sh
for x in podman docker node go python3 jq; do printf '#!/bin/sh\nexit 0\n' >"$tmp/bin/$x"; chmod +x "$tmp/bin/$x"; done
printf 'release/salida/\n' >"$r/.gitignore"
git -C "$r" init -q; git -C "$r" add -A; git -C "$r" -c user.name=x -c user.email=x@x.invalid commit -qm x
PATH="$tmp/bin:$PATH" "$r/release/ensayar.sh" >"$tmp/s" 2>&1 || { echo "  ✗ ensayar falló: $(tail -2 "$tmp/s")"; exit 1; }
c=$(git -C "$r" rev-parse HEAD)
[ -f "$r/release/salida/ensayado-$c" ] && echo "  ✓ deja el sello" || { echo "  ✗ sin sello"; mal=1; }
(cd "$r/release/salida" && sha256sum -c tonatiuh-9.9.9.tar.gz.sha256 >/dev/null 2>&1) && echo "  ✓ y el paquete que probó, con su .sha256, junto al sello" || { echo "  ✗ sin el paquete probado junto al sello: $(ls "$r/release/salida")"; mal=1; }
grep -qx "paquete $(sha256sum "$r/release/salida/tonatiuh-9.9.9.tar.gz" | cut -d' ' -f1) tonatiuh-9.9.9.tar.gz" "$r/release/salida/ensayado-$c" &&
  echo "  ✓ el sello dice qué paquete selló (su suma)" || { echo "  ✗ el sello no lleva la suma del paquete: $(cat "$r/release/salida/ensayado-$c")"; mal=1; }
[ "$mal" = 0 ] && echo "ensayar: todo verde"; exit "$mal"
