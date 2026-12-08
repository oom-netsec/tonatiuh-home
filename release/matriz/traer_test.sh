#!/bin/bash
# traer.sh with a fake curl: a pinned SHA-256 (imagenes.sha256, versioned) wins over what the server says; a cached image is
# checked against it every time; the pinned entry is never overwritten by a different sum (audit 0.3, G11).
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT; fallos=0
bien() { echo "  ✓ $1"; }; mal() { echo "  ✗ $1"; fallos=$((fallos + 1)); }
echo "traer"
m=$tmp/m; mkdir -p "$m" "$tmp/bin" "$tmp/casa"; cp "$R/release/matriz/traer.sh" "$m/"
echo "celda1 https://imagenes.invalid/d/uno.qcow2" >"$m/celdas.txt"
echo "imagen buena" >"$tmp/buena"; buena=$(sha256sum "$tmp/buena" | cut -d' ' -f1)
echo "imagen otra" >"$tmp/otra"
# curl de mentira: el servidor da $tmp/sirve y publica su suma (la que sea: un servidor comprometido miente)
cat >"$tmp/bin/curl" <<C
#!/bin/bash
o=; u=; while [ \$# -gt 0 ]; do case \$1 in -o) o=\$2; shift;; http*) u=\$1;; esac; shift; done
case \$u in *.sha256) sha256sum "$tmp/sirve" | cut -d' ' -f1;; *SUMS|*CHECKSUM|*/) exit 22;; *) cp "$tmp/sirve" "\$o";; esac
C
chmod +x "$tmp/bin/curl"
traer() { env HOME="$tmp/casa" PATH="$tmp/bin:$PATH" "$m/traer.sh" >"$tmp/s" 2>&1; }
# fijada a la buena; el servidor da otra (y su suma): no se acepta y no se reescribe lo fijado
echo "$buena celda1 https://imagenes.invalid/d/uno.qcow2" >"$m/imagenes.sha256"; cp "$tmp/otra" "$tmp/sirve"
traer && mal "a different image than the pinned one was accepted" || bien "a download that does not match the pinned sum is refused"
grep -q "^$buena celda1 " "$m/imagenes.sha256" && bien "the pinned sum is not overwritten" || mal "the pinned sum changed: $(cat "$m/imagenes.sha256")"
# la buena, bajada y fijada; luego alguien cambia la de la caché: se vuelve a comprobar
cp "$tmp/buena" "$tmp/sirve"; traer && bien "the pinned image is accepted" || mal "the pinned image was refused: $(tail -1 "$tmp/s")"
echo "cambiada" >"$tmp/casa/.cache/tonatiuh-producto/vm/celda1.qcow2"; cp "$tmp/otra" "$tmp/sirve"
traer && mal "a changed cached image was accepted" || bien "a cached image is checked against the pinned sum every time"
exit "$fallos"
