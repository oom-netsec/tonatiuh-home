#!/bin/bash
# rehearse.sh leaves, next to the seal, the package it tested and its .sha256 (the temporary clone is deleted on exit: without this, what
# was tested was lost). With a fake repo: fake CI, build and matrix; only what rehearse.sh does with their results is tested.
set -u
# the maintainer's own blocklist (all.sh exports it) would win over the test's: the test uses only its own
unset TONATIUH_BLOCKLIST TONATIUH_LISTA_NEGRA TONATIUH_REPO_URL
R=$(cd "$(dirname "$0")/../.." && pwd); tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT; failed=0
r=$tmp/repo; mkdir -p "$r/release/ci" "$r/release/matrix" "$tmp/bin"
cp "$R/release/rehearse.sh" "$R/release/env.sh" "$r/release/"; echo 9.9.9 >"$r/release/version"
printf '#!/bin/sh\necho "$TONATIUH_BLOCKLIST" >"%s/list-seen"\nexit 0\n' "$tmp" >"$r/release/ci/all.sh"; printf '#!/bin/sh\nexit 0\n' >"$r/release/matrix/matrix.sh"
cat >"$r/release/build.sh" <<C
#!/bin/sh
NO_REPRO=$tmp/no-repro
echo "\${TONATIUH_REPO_URL:-}" >"$tmp/url-seen"
mkdir -p release/output && { echo package; [ ! -f "\$NO_REPRO" ] || pwd; } >release/output/tonatiuh-9.9.9.tar.gz && (cd release/output && sha256sum tonatiuh-9.9.9.tar.gz >tonatiuh-9.9.9.tar.gz.sha256)
C
chmod +x "$r"/release/*.sh "$r"/release/ci/*.sh "$r"/release/matrix/*.sh
for x in podman docker node go python3 jq; do printf '#!/bin/sh\nexit 0\n' >"$tmp/bin/$x"; chmod +x "$tmp/bin/$x"; done
printf 'release/output/\n' >"$r/.gitignore"
git -C "$r" init -q; git -C "$r" add -A; git -C "$r" -c user.name=x -c user.email=x@x.invalid commit -qm x
# without the blacklist it does not even start (audit 0.3, G1)
if env -u TONATIUH_LISTA_NEGRA -u TONATIUH_BLOCKLIST PATH="$tmp/bin:$PATH" "$r/release/rehearse.sh" >"$tmp/s" 2>&1; then echo "  ✗ without the blacklist it should stop"; failed=1
else grep -q 'TONATIUH_BLOCKLIST' "$tmp/s" && echo "  ✓ without the blacklist it stops" || { echo "  ✗ stopped for something else: $(tail -1 "$tmp/s")"; failed=1; }; fi
echo "term" >"$tmp/blocklist"
# a release is built with the public repository's URL (build.sh links it in; it never lives in the tree): without it, no rehearsal
if TONATIUH_LISTA_NEGRA="$tmp/blocklist" PATH="$tmp/bin:$PATH" "$r/release/rehearse.sh" >"$tmp/s" 2>&1; then echo "  ✗ without TONATIUH_REPO_URL it should stop"; failed=1
else grep -q 'TONATIUH_REPO_URL' "$tmp/s" && echo "  ✓ without TONATIUH_REPO_URL it stops" || { echo "  ✗ stopped for something else: $(tail -1 "$tmp/s")"; failed=1; }; fi
export TONATIUH_REPO_URL=https://example.com/someone/tonatiuh/
TONATIUH_LISTA_NEGRA="$tmp/blocklist" PATH="$tmp/bin:$PATH" "$r/release/rehearse.sh" >"$tmp/s" 2>&1 || { echo "  ✗ rehearsing failed: $(tail -2 "$tmp/s")"; exit 1; }
[ "$(cat "$tmp/list-seen" 2>/dev/null)" = "$tmp/blocklist" ] && echo "  ✓ the CI gets the blacklist (through env -i)" || { echo "  ✗ the CI did not get the blacklist"; failed=1; }
[ "$(cat "$tmp/url-seen" 2>/dev/null)" = "$TONATIUH_REPO_URL" ] && echo "  ✓ the build gets TONATIUH_REPO_URL (through env -i)" || { echo "  ✗ the build did not get TONATIUH_REPO_URL: $(cat "$tmp/url-seen" 2>/dev/null)"; failed=1; }
c=$(git -C "$r" rev-parse HEAD)
[ -f "$r/release/output/rehearsed-$c" ] && echo "  ✓ leaves the seal" || { echo "  ✗ no seal"; failed=1; }
(cd "$r/release/output" && sha256sum -c tonatiuh-9.9.9.tar.gz.sha256 >/dev/null 2>&1) && echo "  ✓ and the package it tested, with its .sha256, next to the seal" || { echo "  ✗ the tested package is not next to the seal: $(ls "$r/release/output")"; failed=1; }
grep -qx "paquete $(sha256sum "$r/release/output/tonatiuh-9.9.9.tar.gz" | cut -d' ' -f1) tonatiuh-9.9.9.tar.gz" "$r/release/output/rehearsed-$c" &&
  echo "  ✓ the seal says which package it sealed (its sum)" || { echo "  ✗ the seal does not carry the package's sum: $(cat "$r/release/output/rehearsed-$c")"; failed=1; }
grep -q 'reproducible: two builds' "$tmp/s" && echo "  ✓ builds twice in two clones and compares" || { echo "  ✗ no second build"; failed=1; }
# a build that carries its path is not reproducible: no seal
touch "$tmp/no-repro"; git -C "$r" -c user.name=x -c user.email=x@x.invalid commit -q --allow-empty -m y
if TONATIUH_LISTA_NEGRA="$tmp/blocklist" PATH="$tmp/bin:$PATH" "$r/release/rehearse.sh" >"$tmp/s" 2>&1; then echo "  ✗ a build that differs between clones got a seal"; failed=1
else grep -q 'not reproducible' "$tmp/s" && [ ! -f "$r/release/output/rehearsed-$(git -C "$r" rev-parse HEAD)" ] && echo "  ✓ a build that differs between clones: no seal" || { echo "  ✗ $(tail -1 "$tmp/s")"; failed=1; }; fi
[ "$failed" = 0 ] && echo "rehearse: all green"; exit "$failed"
