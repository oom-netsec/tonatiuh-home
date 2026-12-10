#!/bin/bash
# The release signature (ssh-keygen -Y, namespace tonatiuh-release): sign.sh signs with the key whose PATH it gets, and
# install.sh checks the package's SHA256SUMS always and, when the .sig is next to the package, its signature; without a .sig it
# warns and goes on, and with --exigir-firma it stops. A TEST key, made here in a temporary folder.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
fallos=0; bien() { echo "  ✓ $1"; }; mal() { echo "  ✗ $1"; fallos=$((fallos + 1)); }
echo "firma"
ssh-keygen -q -t ed25519 -N '' -C prueba -f "$tmp/llave"; ssh-keygen -q -t ed25519 -N '' -C otra -f "$tmp/otra"
armar() { # a package 9.9.9 next to its tar.gz, with a fake «tonatiuh» that only says it ran
  rm -rf "$tmp/d"; mkdir -p "$tmp/d/9.9.9"
  cp "$R/release/install.sh" "$tmp/d/9.9.9/"; printf '#!/bin/sh\necho "instalar corrió: $*"\n' >"$tmp/d/9.9.9/tonatiuh"
  printf 'version=9.9.9\n' >"$tmp/d/9.9.9/version.txt"; cp "$tmp/llave.pub" "$tmp/d/tonatiuh-release.pub"   # a Release asset, downloaded next to the package
  (cd "$tmp/d/9.9.9" && find . -type f ! -name SHA256SUMS -printf '%P\0' | sort -z | xargs -0 sha256sum >SHA256SUMS)
  tar -C "$tmp/d" -czf "$tmp/d/tonatiuh-9.9.9.tar.gz" 9.9.9
}
corre() { LANG=C.UTF-8 sh "$tmp/d/9.9.9/install.sh" "$@" >"$tmp/s" 2>&1; }
armar; "$R/release/sign.sh" "$tmp/llave" "$tmp/d/tonatiuh-9.9.9.tar.gz" >/dev/null 2>&1 || mal "sign.sh failed"
[ -s "$tmp/d/tonatiuh-9.9.9.tar.gz.sig" ] && bien "sign.sh leaves the .sig next to the file" || mal "no .sig"
corre --plan && grep -q 'instalar corrió: install --plan' "$tmp/s" && grep -qi 'signature.*ok\|good signature' "$tmp/s" && bien "a good signature: it installs, and says so" || mal "good signature: $(cat "$tmp/s")"
corre --exigir-firma --plan && grep -q 'instalar corrió: install --plan$' "$tmp/s" && bien "--exigir-firma with a good signature: goes on, without passing the option along" || mal "--exigir-firma: $(cat "$tmp/s")"
echo cambiado >>"$tmp/d/9.9.9/tonatiuh"; corre --plan; ! grep -q 'instalar corrió' "$tmp/s" && grep -q SHA256SUMS "$tmp/s" && bien "a changed file in the folder: stops (SHA256SUMS)" || mal "changed file: $(cat "$tmp/s")"
armar; ssh-keygen -q -Y sign -f "$tmp/otra" -n tonatiuh-release "$tmp/d/tonatiuh-9.9.9.tar.gz" 2>/dev/null
corre --plan; ! grep -q 'instalar corrió' "$tmp/s" && bien "a signature by another key: stops" || mal "another key: $(cat "$tmp/s")"
armar; ssh-keygen -q -Y sign -f "$tmp/llave" -n otro-espacio "$tmp/d/tonatiuh-9.9.9.tar.gz" 2>/dev/null
corre --plan; ! grep -q 'instalar corrió' "$tmp/s" && bien "a signature in another namespace: stops" || mal "another namespace: $(cat "$tmp/s")"
armar; corre --plan; grep -q 'instalar corrió' "$tmp/s" && grep -qi "signature was not checked" "$tmp/s" && bien "without a .sig: warns and goes on with SHA-256" || mal "no sig: $(cat "$tmp/s")"
corre --exigir-firma --plan; ! grep -q 'instalar corrió' "$tmp/s" && bien "without a .sig and --exigir-firma: stops" || mal "no sig + --exigir-firma: $(cat "$tmp/s")"
# the public key does not travel inside the package; without it next to the package: --llave, or --exigir-firma stops
armar; "$R/release/sign.sh" "$tmp/llave" "$tmp/d/tonatiuh-9.9.9.tar.gz" >/dev/null 2>&1; rm "$tmp/d/tonatiuh-release.pub"
[ ! -e "$tmp/d/9.9.9/firma" ] && ! tar -tzf "$tmp/d/tonatiuh-9.9.9.tar.gz" | grep -q '\.pub$' && bien "the public key is not inside the package" || mal "a .pub inside the package"
corre --exigir-firma --plan; ! grep -q 'instalar corrió' "$tmp/s" && grep -q 'tonatiuh-release.pub' "$tmp/s" && bien "without the public key and --exigir-firma: stops, and says which file is missing" || mal "no pub: $(cat "$tmp/s")"
corre --llave "$tmp/llave.pub" --exigir-firma --plan && grep -q 'instalar corrió: install --plan$' "$tmp/s" && bien "--llave <path>: checks with that key, and neither option is passed along" || mal "--llave: $(cat "$tmp/s")"
# 0.4: the English options; the Spanish ones above stay as aliases until 1.0
corre --key "$tmp/llave.pub" --require-signature --plan && grep -q 'instalar corrió: install --plan$' "$tmp/s" && bien "--key and --require-signature (0.4 names): checked, and neither passed along" || mal "--key: $(cat "$tmp/s")"
corre --llave "$tmp/otra.pub" --plan; ! grep -q 'instalar corrió' "$tmp/s" && bien "--llave with another key: stops" || mal "--llave other: $(cat "$tmp/s")"
"$R/release/sign.sh" "$tmp/no-existe" "$tmp/d/tonatiuh-9.9.9.tar.gz" >/dev/null 2>&1 && mal "sign.sh with a missing key should fail" || bien "sign.sh without the key: fails"
echo; [ "$fallos" = 0 ] && echo "firma: todo verde" || echo "firma: $fallos rojos"; [ "$fallos" = 0 ]
