#!/bin/bash
# rehearse.sh deja, junto al sello, el paquete que probó y su .sha256 (el clon temporal se borra al salir: sin esto, lo probado se
# perdía). Con un repo de mentira: CI, construir y matriz falsos; solo se prueba lo que rehearse.sh hace con sus resultados.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT; mal=0
r=$tmp/repo; mkdir -p "$r/release/ci" "$r/release/matrix" "$tmp/bin"
cp "$R/release/rehearse.sh" "$R/release/env.sh" "$r/release/"; echo 9.9.9 >"$r/release/version"
printf '#!/bin/sh\necho "$TONATIUH_BLOCKLIST" >"%s/lista-vista"\nexit 0\n' "$tmp" >"$r/release/ci/all.sh"; printf '#!/bin/sh\nexit 0\n' >"$r/release/matrix/matrix.sh"
cat >"$r/release/build.sh" <<C
#!/bin/sh
NO_REPRO=$tmp/no-repro
mkdir -p release/output && { echo paquete; [ ! -f "\$NO_REPRO" ] || pwd; } >release/output/tonatiuh-9.9.9.tar.gz && (cd release/output && sha256sum tonatiuh-9.9.9.tar.gz >tonatiuh-9.9.9.tar.gz.sha256)
C
chmod +x "$r"/release/*.sh "$r"/release/ci/*.sh "$r"/release/matrix/*.sh
for x in podman docker node go python3 jq; do printf '#!/bin/sh\nexit 0\n' >"$tmp/bin/$x"; chmod +x "$tmp/bin/$x"; done
printf 'release/output/\n' >"$r/.gitignore"
git -C "$r" init -q; git -C "$r" add -A; git -C "$r" -c user.name=x -c user.email=x@x.invalid commit -qm x
# without the blacklist it does not even start (audit 0.3, G1)
if env -u TONATIUH_LISTA_NEGRA -u TONATIUH_BLOCKLIST PATH="$tmp/bin:$PATH" "$r/release/rehearse.sh" >"$tmp/s" 2>&1; then echo "  ✗ without the blacklist it should stop"; mal=1
else grep -q 'TONATIUH_BLOCKLIST' "$tmp/s" && echo "  ✓ without the blacklist it stops" || { echo "  ✗ stopped for something else: $(tail -1 "$tmp/s")"; mal=1; }; fi
echo "termino" >"$tmp/negra"
TONATIUH_LISTA_NEGRA="$tmp/negra" PATH="$tmp/bin:$PATH" "$r/release/rehearse.sh" >"$tmp/s" 2>&1 || { echo "  ✗ ensayar falló: $(tail -2 "$tmp/s")"; exit 1; }
[ "$(cat "$tmp/lista-vista" 2>/dev/null)" = "$tmp/negra" ] && echo "  ✓ the CI gets the blacklist (through env -i)" || { echo "  ✗ the CI did not get the blacklist"; mal=1; }
c=$(git -C "$r" rev-parse HEAD)
[ -f "$r/release/output/rehearsed-$c" ] && echo "  ✓ deja el sello" || { echo "  ✗ sin sello"; mal=1; }
(cd "$r/release/output" && sha256sum -c tonatiuh-9.9.9.tar.gz.sha256 >/dev/null 2>&1) && echo "  ✓ y el paquete que probó, con su .sha256, junto al sello" || { echo "  ✗ sin el paquete probado junto al sello: $(ls "$r/release/output")"; mal=1; }
grep -qx "paquete $(sha256sum "$r/release/output/tonatiuh-9.9.9.tar.gz" | cut -d' ' -f1) tonatiuh-9.9.9.tar.gz" "$r/release/output/rehearsed-$c" &&
  echo "  ✓ el sello dice qué paquete selló (su suma)" || { echo "  ✗ el sello no lleva la suma del paquete: $(cat "$r/release/output/rehearsed-$c")"; mal=1; }
grep -q 'reproducible: two builds' "$tmp/s" && echo "  ✓ builds twice in two clones and compares" || { echo "  ✗ no second build"; mal=1; }
# a build that carries its path is not reproducible: no seal
touch "$tmp/no-repro"; git -C "$r" -c user.name=x -c user.email=x@x.invalid commit -q --allow-empty -m y
if TONATIUH_LISTA_NEGRA="$tmp/negra" PATH="$tmp/bin:$PATH" "$r/release/rehearse.sh" >"$tmp/s" 2>&1; then echo "  ✗ a build that differs between clones got a seal"; mal=1
else grep -q 'no es reproducible' "$tmp/s" && [ ! -f "$r/release/output/rehearsed-$(git -C "$r" rev-parse HEAD)" ] && echo "  ✓ a build that differs between clones: no seal" || { echo "  ✗ $(tail -1 "$tmp/s")"; mal=1; }; fi
[ "$mal" = 0 ] && echo "ensayar: todo verde"; exit "$mal"
