#!/bin/bash
# rehearse.sh leaves, next to the seal, the package it tested and its .sha256 (the temporary clone is deleted on exit: without this, what
# was tested was lost). With a fake repo: fake CI, build and matrix; only what rehearse.sh does with their results is tested.
set -u
# the maintainer's own blocklist (all.sh exports it) would win over the test's: the test uses only its own
unset TONATIUH_BLOCKLIST TONATIUH_LISTA_NEGRA TONATIUH_REPO_URL TONATIUH_FROM TONATIUH_FROM_04 TONATIUH_FROM_02
R=$(cd "$(dirname "$0")/../.." && pwd); tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT; failed=0
r=$tmp/repo; mkdir -p "$r/release/ci" "$r/release/matrix" "$tmp/bin"
cp "$R/release/rehearse.sh" "$R/release/env.sh" "$r/release/"; echo 9.9.9 >"$r/release/version"
# the fakes fail when their flag file exists in $tmp: ci-fails, matrix-fails, build-fails-once (only the first build), bad-sum
printf '#!/bin/sh\necho "$TONATIUH_BLOCKLIST" >"%s/list-seen"; echo "${LEAKED:-}" >"%s/leak-seen"\n[ ! -f "%s/ci-fails" ] || exit 2\n' "$tmp" "$tmp" "$tmp" >"$r/release/ci/all.sh"
printf '#!/bin/sh\necho "$*" >"%s/matrix-args"\necho "${TONATIUH_FROM:-}" >"%s/from-seen"\necho "${TONATIUH_FROM_04:-}" >"%s/from04-seen"\necho "${TONATIUH_FROM_02:-}" >"%s/from02-seen"\nprintf "| cell1 | abc | green |\\n" >release/matrix/result-9.9.md\n[ ! -f "%s/matrix-fails" ] || exit 1\n' "$tmp" "$tmp" "$tmp" "$tmp" "$tmp" >"$r/release/matrix/matrix.sh"
cat >"$r/release/build.sh" <<C
#!/bin/sh
NO_REPRO=$tmp/no-repro
echo "\${TONATIUH_REPO_URL:-}" >"$tmp/url-seen"
mkdir -p release/output && { echo package; [ ! -f "\$NO_REPRO" ] || pwd; } >release/output/tonatiuh-9.9.9.tar.gz && (cd release/output && sha256sum tonatiuh-9.9.9.tar.gz >tonatiuh-9.9.9.tar.gz.sha256)
echo "RELEASES='https://example.com/someone/tonatiuh/releases'" >release/output/get.sh
[ ! -f "$tmp/bad-sum" ] || printf '%064d  tonatiuh-9.9.9.tar.gz\n' 0 >release/output/tonatiuh-9.9.9.tar.gz.sha256
[ ! -f "$tmp/build-fails-once" ] || { rm -f "$tmp/build-fails-once"; exit 1; }
C
# the SD image, its check and the offline cells (audit 0.5 S5): fakes that say they ran; the cell with a router fails when
# $tmp/offline-fails exists, the one without when $tmp/offline-no-router-fails does
mkdir -p "$r/release/sd-image"
printf '#!/bin/sh\necho "sd-build $*" >>"%s/sd"\nv=$(cat release/version); echo image | xz >release/output/tonatiuh-$v-raspberrypi-arm64.img.xz; (cd release/output && sha256sum tonatiuh-$v-raspberrypi-arm64.img.xz >tonatiuh-$v-raspberrypi-arm64.img.xz.sha256); echo "docker.io 1" >release/output/tonatiuh-$v-raspberrypi-arm64.engine.txt\n' "$tmp" >"$r/release/sd-image/build.sh"
printf '#!/bin/sh\necho "sd-check $*" >>"%s/sd"\n' "$tmp" >"$r/release/sd-image/check.sh"
printf '#!/bin/sh\necho "offline $*" >>"%s/sd"\ncase "$*" in *--no-router) [ ! -f "%s/offline-no-router-fails" ] ;; *) [ ! -f "%s/offline-fails" ] ;; esac\n' "$tmp" "$tmp" "$tmp" >"$r/release/sd-image/offline-test.sh"
printf '#!/bin/sh\nwhile [ "${1#--}" != "$1" ]; do shift; done\nexec "$@"\n' >"$tmp/bin/sudo"; chmod +x "$tmp/bin/sudo"
chmod +x "$r"/release/*.sh "$r"/release/ci/*.sh "$r"/release/matrix/*.sh "$r"/release/sd-image/*.sh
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
# the update cells (audit 0.4, R9) update from the sealed 0.3.1 package, kept outside the repo: without TONATIUH_FROM, no rehearsal
if TONATIUH_LISTA_NEGRA="$tmp/blocklist" PATH="$tmp/bin:$PATH" "$r/release/rehearse.sh" >"$tmp/s" 2>&1; then echo "  ✗ without TONATIUH_FROM it should stop"; failed=1
else grep -q 'TONATIUH_FROM' "$tmp/s" && echo "  ✓ without TONATIUH_FROM it stops" || { echo "  ✗ stopped for something else: $(tail -1 "$tmp/s")"; failed=1; }; fi
echo package-0.3.1 >"$tmp/from.tar.gz"; export TONATIUH_FROM=$tmp/from.tar.gz
# and from the sealed 0.4.0 package (design 0.5 §4): without TONATIUH_FROM_04, no rehearsal either
if TONATIUH_LISTA_NEGRA="$tmp/blocklist" PATH="$tmp/bin:$PATH" "$r/release/rehearse.sh" >"$tmp/s" 2>&1; then echo "  ✗ without TONATIUH_FROM_04 it should stop"; failed=1
else grep -q 'TONATIUH_FROM_04' "$tmp/s" && echo "  ✓ without TONATIUH_FROM_04 it stops" || { echo "  ✗ stopped for something else: $(tail -1 "$tmp/s")"; failed=1; }; fi
echo package-0.4.0 >"$tmp/from04.tar.gz"; export TONATIUH_FROM_04=$tmp/from04.tar.gz
# and from 0.2.0 built from its tag (verification 0.5b XT1): without TONATIUH_FROM_02, no rehearsal either
if TONATIUH_LISTA_NEGRA="$tmp/blocklist" PATH="$tmp/bin:$PATH" "$r/release/rehearse.sh" >"$tmp/s" 2>&1; then echo "  ✗ without TONATIUH_FROM_02 it should stop"; failed=1
else grep -q 'TONATIUH_FROM_02' "$tmp/s" && echo "  ✓ without TONATIUH_FROM_02 it stops" || { echo "  ✗ stopped for something else: $(tail -1 "$tmp/s")"; failed=1; }; fi
echo package-0.2.0 >"$tmp/from02.tar.gz"; export TONATIUH_FROM_02=$tmp/from02.tar.gz
LEAKED=yes TONATIUH_LISTA_NEGRA="$tmp/blocklist" PATH="$tmp/bin:$PATH" "$r/release/rehearse.sh" >"$tmp/s" 2>&1 || { echo "  ✗ rehearsing failed: $(tail -2 "$tmp/s")"; exit 1; }
[ -f "$tmp/leak-seen" ] && [ -z "$(cat "$tmp/leak-seen")" ] && echo "  ✓ the caller's other variables do not reach the CI (env -i)" || { echo "  ✗ a caller's variable reached the CI"; failed=1; }
[ "$(cat "$tmp/matrix-args" 2>/dev/null)" = "--full release/output/tonatiuh-9.9.9.tar.gz" ] && echo "  ✓ the full matrix runs on the package" || { echo "  ✗ the matrix ran as: $(cat "$tmp/matrix-args" 2>/dev/null)"; failed=1; }
[ "$(cat "$tmp/list-seen" 2>/dev/null)" = "$tmp/blocklist" ] && echo "  ✓ the CI gets the blacklist (through env -i)" || { echo "  ✗ the CI did not get the blacklist"; failed=1; }
[ "$(cat "$tmp/from-seen" 2>/dev/null)" = "$TONATIUH_FROM" ] && echo "  ✓ the matrix gets TONATIUH_FROM (through env -i)" || { echo "  ✗ the matrix did not get TONATIUH_FROM: $(cat "$tmp/from-seen" 2>/dev/null)"; failed=1; }
[ "$(cat "$tmp/from04-seen" 2>/dev/null)" = "$TONATIUH_FROM_04" ] && echo "  ✓ the matrix gets TONATIUH_FROM_04 (through env -i)" || { echo "  ✗ the matrix did not get TONATIUH_FROM_04: $(cat "$tmp/from04-seen" 2>/dev/null)"; failed=1; }
[ "$(cat "$tmp/from02-seen" 2>/dev/null)" = "$TONATIUH_FROM_02" ] && echo "  ✓ the matrix gets TONATIUH_FROM_02 (through env -i)" || { echo "  ✗ the matrix did not get TONATIUH_FROM_02: $(cat "$tmp/from02-seen" 2>/dev/null)"; failed=1; }
[ "$(cat "$tmp/url-seen" 2>/dev/null)" = "$TONATIUH_REPO_URL" ] && echo "  ✓ the build gets TONATIUH_REPO_URL (through env -i)" || { echo "  ✗ the build did not get TONATIUH_REPO_URL: $(cat "$tmp/url-seen" 2>/dev/null)"; failed=1; }
c=$(git -C "$r" rev-parse HEAD)
[ -f "$r/release/output/rehearsed-$c" ] && echo "  ✓ leaves the seal" || { echo "  ✗ no seal"; failed=1; }
(cd "$r/release/output" && sha256sum -c tonatiuh-9.9.9.tar.gz.sha256 >/dev/null 2>&1) && echo "  ✓ and the package it tested, with its .sha256, next to the seal" || { echo "  ✗ the tested package is not next to the seal: $(ls "$r/release/output")"; failed=1; }
grep -qx "paquete $(sha256sum "$r/release/output/tonatiuh-9.9.9.tar.gz" | cut -d' ' -f1) tonatiuh-9.9.9.tar.gz" "$r/release/output/rehearsed-$c" &&
  echo "  ✓ the seal says which package it sealed (its sum)" || { echo "  ✗ the seal does not carry the package's sum: $(cat "$r/release/output/rehearsed-$c")"; failed=1; }
grep -qx "RELEASES='https://example.com/someone/tonatiuh/releases'" "$r/release/output/get.sh" 2>/dev/null && echo "  ✓ and the get.sh that build made, for the Release (audit 0.5 T2)" || { echo "  ✗ the built get.sh is not next to the seal: $(ls "$r/release/output")"; failed=1; }
img=tonatiuh-9.9.9-raspberrypi-arm64.img.xz
grep -q "^sd-build release/output/tonatiuh-9.9.9.tar.gz$" "$tmp/sd" && grep -q "^sd-check release/output/$img release/output/tonatiuh-9.9.9.tar.gz$" "$tmp/sd" &&
  grep -qx "offline release/output/$img" "$tmp/sd" && grep -qx "offline release/output/$img --no-router" "$tmp/sd" &&
  echo "  ✓ the SD image from the sealed package, its check and both offline cells run (audit 0.5 S5)" || { echo "  ✗ the SD steps: $(cat "$tmp/sd" 2>/dev/null)"; failed=1; }
grep -qx "imagen $(cut -d' ' -f1 "$r/release/output/$img.sha256" 2>/dev/null) $img" "$r/release/output/rehearsed-$c" &&
  grep -qx 'offline pi-imagen-sin-red green' "$r/release/output/rehearsed-$c" && grep -qx 'offline pi-imagen-sin-red-sin-router green' "$r/release/output/rehearsed-$c" &&
  (cd "$r/release/output" && sha256sum -c "$img.sha256" >/dev/null 2>&1) && [ -s "$r/release/output/tonatiuh-9.9.9-raspberrypi-arm64.engine.txt" ] &&
  echo "  ✓ the seal records the image's sum and both offline cells; the image and its engine versions are next to it" || { echo "  ✗ the seal: $(cat "$r/release/output/rehearsed-$c" 2>/dev/null)"; failed=1; }
# audit 0.5 G4: the matrix's results outlive the clone, next to the seal, and the seal names them by their sum
grep -qx '| cell1 | abc | green |' "$r/release/output/result-9.9.md" 2>/dev/null &&
  grep -qx "matriz $(sha256sum <"$r/release/output/result-9.9.md" | cut -d' ' -f1) result-9.9.md" "$r/release/output/rehearsed-$c" &&
  echo "  ✓ the matrix's results are kept next to the seal, which names them by their sum" || { echo "  ✗ the matrix's results: $(ls "$r/release/output"; cat "$r/release/output/rehearsed-$c")"; failed=1; }
# verification 0.5b: the seal holds those lines and no other (a second «matriz» or «imagen» line would let another file pass)
[ "$(cut -d' ' -f1 "$r/release/output/rehearsed-$c" | tr '\n' ' ')" = "CI, paquete imagen offline offline matriz " ] &&
  echo "  ✓ the seal has exactly its six lines" || { echo "  ✗ the seal's lines: $(cat "$r/release/output/rehearsed-$c")"; failed=1; }
grep -q 'reproducible: two builds' "$tmp/s" && echo "  ✓ builds twice in two clones and compares" || { echo "  ✗ no second build"; failed=1; }
# a failing step, a dirty tree or a package that does not match its sum: no seal (audit 0.4, R11)
no_seal() {  # <case> <flag file in $tmp, or «dirty»> <text expected in the output>
  rm -f "$r"/release/output/rehearsed-* "$tmp/matrix-args"; if [ "$2" = dirty ]; then touch "$r/dirty"; else touch "$tmp/$2"; fi
  if TONATIUH_LISTA_NEGRA="$tmp/blocklist" PATH="$tmp/bin:$PATH" "$r/release/rehearse.sh" >"$tmp/s" 2>&1; then echo "  ✗ $1: it went green"; failed=1
  elif ls "$r"/release/output/rehearsed-* >/dev/null 2>&1; then echo "  ✗ $1: a seal was left"; failed=1
  elif [ -n "$3" ] && ! grep -q -- "$3" "$tmp/s"; then echo "  ✗ $1: stopped for something else: $(tail -1 "$tmp/s")"; failed=1
  else echo "  ✓ $1: no seal"; fi
  rm -f "$r/dirty" "$tmp/$2"
}
no_seal "the CI fails" ci-fails ''
no_seal "the first build fails" build-fails-once ''
no_seal "the matrix fails" matrix-fails ''
no_seal "the offline cell with a router fails" offline-fails ''
no_seal "the offline cell without a router fails" offline-no-router-fails ''
no_seal "uncommitted changes" dirty 'uncommitted changes'
no_seal "the package does not match its .sha256" bad-sum 'FAILED'
[ ! -f "$tmp/matrix-args" ] && echo "  ✓ and the matrix never ran on that package" || { echo "  ✗ the matrix ran on a package that does not match its sum"; failed=1; }
# a build that carries its path is not reproducible: no seal
touch "$tmp/no-repro"; git -C "$r" -c user.name=x -c user.email=x@x.invalid commit -q --allow-empty -m y
if TONATIUH_LISTA_NEGRA="$tmp/blocklist" PATH="$tmp/bin:$PATH" "$r/release/rehearse.sh" >"$tmp/s" 2>&1; then echo "  ✗ a build that differs between clones got a seal"; failed=1
else grep -q 'not reproducible' "$tmp/s" && [ ! -f "$r/release/output/rehearsed-$(git -C "$r" rev-parse HEAD)" ] && echo "  ✓ a build that differs between clones: no seal" || { echo "  ✗ $(tail -1 "$tmp/s")"; failed=1; }; fi
[ "$failed" = 0 ] && echo "rehearse: all green"; exit "$failed"
