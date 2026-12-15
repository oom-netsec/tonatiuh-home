#!/bin/bash
# assemble.sh (audit 0.5 T2, G8): the Release's assets from a sealed rehearsal and the SD image: the package, the image, get.sh,
# their .sha256, the public key and one SHA256SUMS over the package, the image and get.sh, as get.sh reads it. get.sh run against
# exactly that set, signed (here with a test key), installs; anything not sealed, not matching its sum or not built is refused.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); tmp=$(mktemp -d); srv=; trap '[ -z "$srv" ] || kill "$srv" 2>/dev/null; rm -rf "$tmp"' EXIT; failures=0
ok() { echo "  ✓ $1"; }; fail() { echo "  ✗ $1"; failures=$((failures + 1)); }
echo "assemble the Release"
ssh-keygen -q -t ed25519 -N '' -C test -f "$tmp/key"
port=$(python3 -I -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])')
out=$tmp/out; mkdir -p "$out" "$tmp/p/9.9.9"   # what a rehearsal leaves, and the image next to it
printf 'version=9.9.9\n' >"$tmp/p/9.9.9/version.txt"; printf '#!/bin/sh\necho "install.sh $*" >>"%s/ran"\n' "$tmp" >"$tmp/p/9.9.9/install.sh"
printf '#!/bin/sh\necho "tonatiuh $*" >>"%s/ran"\n' "$tmp" >"$tmp/p/9.9.9/tonatiuh"
tar -C "$tmp/p" -czf "$out/tonatiuh-9.9.9.tar.gz" 9.9.9; echo image | xz >"$out/tonatiuh-9.9.9-raspberrypi-arm64.img.xz"; echo "docker.io 26.1.5" >"$out/tonatiuh-9.9.9-raspberrypi-arm64.engine.txt"
(cd "$out" && sha256sum tonatiuh-9.9.9.tar.gz >tonatiuh-9.9.9.tar.gz.sha256 && sha256sum tonatiuh-9.9.9-raspberrypi-arm64.img.xz >tonatiuh-9.9.9-raspberrypi-arm64.img.xz.sha256)
printf 'CI, paquete y matriz 2026-01-01T00:00Z\npaquete %s tonatiuh-9.9.9.tar.gz\nimagen %s tonatiuh-9.9.9-raspberrypi-arm64.img.xz\noffline pi-imagen-sin-red green\noffline pi-imagen-sin-red-sin-router green\nmatriz %s result-9.9.md\n' \
  "$(sha256sum "$out/tonatiuh-9.9.9.tar.gz" | cut -d' ' -f1)" "$(sha256sum "$out/tonatiuh-9.9.9-raspberrypi-arm64.img.xz" | cut -d' ' -f1)" \
  "$(printf '| cell1 | abc | verde |\n' | tee "$out/result-9.9.md" | sha256sum | cut -d' ' -f1)" >"$out/rehearsed-abc"
"$R/release/tools/get-for.sh" "$R/release/get.sh" "$tmp/key.pub" "http://127.0.0.1:$port/r" 9.9.9 >"$out/get.sh"   # stamped with the package's version
asm() { rm -rf "$tmp/pub"; TONATIUH_TEST=1 TONATIUH_RELEASE_PUB="$tmp/key.pub" "$R/release/assemble.sh" "$out" "$tmp/pub" >"$tmp/s" 2>&1; }
asm || fail "assemble.sh failed: $(tail -3 "$tmp/s")"
p=$tmp/pub
[ "$(cd "$p" && ls | LC_ALL=C sort | tr '\n' ' ')" = "SHA256SUMS get.sh tonatiuh-9.9.9-raspberrypi-arm64.engine.txt tonatiuh-9.9.9-raspberrypi-arm64.img.xz tonatiuh-9.9.9-raspberrypi-arm64.img.xz.sha256 tonatiuh-9.9.9.tar.gz tonatiuh-9.9.9.tar.gz.sha256 tonatiuh-release.pub " ] &&
  ok "the set: package, image (and its engine versions), get.sh, their .sha256, the public key and SHA256SUMS" || fail "the set: $(ls "$p" | tr '\n' ' ')"
[ "$(cut -c67- "$p/SHA256SUMS" | sort | tr '\n' ' ')" = "get.sh tonatiuh-9.9.9-raspberrypi-arm64.img.xz tonatiuh-9.9.9.tar.gz " ] && ! grep -q $'\r' "$p/SHA256SUMS" &&
  grep -qE '^[0-9a-f]{64}  tonatiuh-9\.9\.9\.tar\.gz$' "$p/SHA256SUMS" && (cd "$p" && sha256sum -c SHA256SUMS >/dev/null) &&
  ok "SHA256SUMS: the package, the image and get.sh, in sha256sum's text form (two spaces, LF), and it checks" || fail "SHA256SUMS: $(cat "$p/SHA256SUMS")"
grep -q "release/sign.sh <release private key> $p/tonatiuh-9.9.9.tar.gz $p/tonatiuh-9.9.9-raspberrypi-arm64.img.xz $p/get.sh $p/SHA256SUMS" "$tmp/s" &&
  ok "it prints the owner's signing command, get.sh included" || fail "no signing command: $(tail -3 "$tmp/s")"
# signed (test key), served as a Release: get.sh from the set installs from it
for f in tonatiuh-9.9.9.tar.gz tonatiuh-9.9.9-raspberrypi-arm64.img.xz get.sh SHA256SUMS; do ssh-keygen -q -Y sign -f "$tmp/key" -n tonatiuh-release "$p/$f"; done
mkdir -p "$tmp/www/r/download" "$tmp/www/r/latest"; cp -a "$p" "$tmp/www/r/download/v9.9.9"; ln -s ../download/v9.9.9 "$tmp/www/r/latest/download"
(cd "$tmp/www" && exec python3 -I -m http.server --bind 127.0.0.1 "$port" >/dev/null 2>&1) & srv=$!
for _ in $(seq 50); do curl -fs "http://127.0.0.1:$port/r/latest/download/SHA256SUMS" >/dev/null && break; sleep 0.1; done
mkdir -p "$tmp/bin"; printf '#!/bin/sh\n[ "$1" = -u ] && echo 0 || exec /usr/bin/id "$@"\n' >"$tmp/bin/id"; chmod +x "$tmp/bin/id"
env -i PATH="$tmp/bin:/usr/bin:/bin" HOME="$tmp" TONATIUH_ROOT="$tmp/none" sh "$tmp/www/r/download/v9.9.9/get.sh" --yes >"$tmp/g" 2>&1 &&
  grep -q '^install.sh --require-signature' "$tmp/ran" 2>/dev/null && ok "get.sh, run against exactly that set, signed: installs" || fail "get.sh against the set: $(tail -3 "$tmp/g")"
# refused: a package no rehearsal sealed, a .sha256 that does not match, get.sh as it is in the tree, a publish folder already there
cp "$out/rehearsed-abc" "$tmp/seal.keep"; sed -i 's/^paquete [0-9a-f]*/paquete '"$(printf '%064d' 0)"'/' "$out/rehearsed-abc"
asm && fail "an unsealed package was assembled" || { grep -q 'sealed' "$tmp/s" && ok "a package no rehearsal sealed: refused" || fail "unsealed: $(tail -1 "$tmp/s")"; }; cp "$tmp/seal.keep" "$out/rehearsed-abc"
# audit 0.5 S5/G4: an image the seal does not record (its sum) with both offline cells green is not published
for drop in '^imagen ' 'sin-red green' 'sin-router green'; do
  cp "$tmp/seal.keep" "$out/rehearsed-abc"; sed -i "/$drop/d" "$out/rehearsed-abc"
  asm && fail "assembled with the seal's «$drop» line missing" || { grep -qE 'image|offline' "$tmp/s" && ok "the seal without «$drop»: refused" || fail "seal without $drop: $(tail -1 "$tmp/s")"; }
done; cp "$tmp/seal.keep" "$out/rehearsed-abc"
# verification 0.5b (G4): the matrix's results the seal names by their sum are next to it, unchanged
for bad in drop edit; do
  if [ "$bad" = drop ]; then sed -i '/^matriz /d' "$out/rehearsed-abc"; else echo edited >>"$out/result-9.9.md"; fi
  asm && fail "assembled with the matrix's results $bad" || { grep -q 'matrix' "$tmp/s" && ok "the matrix's results not the sealed ones ($bad): refused" || fail "matrix $bad: $(tail -1 "$tmp/s")"; }
  cp "$tmp/seal.keep" "$out/rehearsed-abc"; printf '| cell1 | abc | verde |\n' >"$out/result-9.9.md"
done
cp "$out/tonatiuh-9.9.9-raspberrypi-arm64.img.xz.sha256" "$tmp/sha.keep"; sed -i 's/^./0/; s/^0/1/' "$out/tonatiuh-9.9.9-raspberrypi-arm64.img.xz.sha256"
asm && fail "an image that does not match its .sha256 was assembled" || { grep -q 'sha256' "$tmp/s" && ok "an image that does not match its .sha256: refused" || fail "bad sum: $(tail -1 "$tmp/s")"; }; cp "$tmp/sha.keep" "$out/tonatiuh-9.9.9-raspberrypi-arm64.img.xz.sha256"
# audit 0.5 S17: the engine's package versions go with the image; without them nothing is assembled
mv "$out/tonatiuh-9.9.9-raspberrypi-arm64.engine.txt" "$tmp/engine.keep"
asm && fail "assembled without the engine's versions" || { grep -q 'engine.txt is missing' "$tmp/s" && ok "no engine.txt next to the image: refused" || fail "no engine.txt: $(tail -1 "$tmp/s")"; }
mv "$tmp/engine.keep" "$out/tonatiuh-9.9.9-raspberrypi-arm64.engine.txt"
cp "$out/get.sh" "$tmp/get.keep"; cp "$R/release/get.sh" "$out/get.sh"
asm && fail "an unbuilt get.sh was assembled" || { grep -q 'get.sh' "$tmp/s" && ok "get.sh as it is in the tree (no Releases URL): refused" || fail "unbuilt get.sh: $(tail -1 "$tmp/s")"; }; cp "$tmp/get.keep" "$out/get.sh"
# verification 0.5 VT7: the rest of get.sh is this tree's too, not only its two built lines: an edited or stale one is refused
sed -i 's/^set -eu$/set -eu; echo edited/' "$out/get.sh"
asm && fail "an edited get.sh was assembled" || { grep -q 'get.sh' "$tmp/s" && ok "a get.sh edited after it was built (its URL and key right): refused" || fail "edited get.sh: $(tail -1 "$tmp/s")"; }; cp "$tmp/get.keep" "$out/get.sh"
# outside test mode the test copy of get.sh (a local http URL, a key that is not the release key) is never assembled
rm -rf "$tmp/pub3"; env -u TONATIUH_TEST -u TONATIUH_RELEASE_PUB "$R/release/assemble.sh" "$out" "$tmp/pub3" >"$tmp/s" 2>&1 &&
  fail "a test get.sh was assembled outside test mode" || { [ ! -e "$tmp/pub3" ] && grep -q 'get.sh' "$tmp/s" && ok "outside test mode, a test get.sh (local URL, test key): refused" || fail "test get.sh outside test mode: $(tail -1 "$tmp/s")"; }
"$R/release/tools/get-for.sh" "$R/release/get.sh" "$tmp/key.pub" "https://example.com/someone/tonatiuh/releases" >"$out/get.sh"
rm -rf "$tmp/pub3"; env -u TONATIUH_TEST -u TONATIUH_RELEASE_PUB "$R/release/assemble.sh" "$out" "$tmp/pub3" >"$tmp/s" 2>&1 &&
  fail "a get.sh with another key was assembled" || { grep -q 'key' "$tmp/s" && ok "a get.sh whose pinned key is not the release key: refused" || fail "other key: $(tail -1 "$tmp/s")"; }
# audit 0.5 S13: a Releases URL of an owner alone (no repository) is not a repository's
"$R/release/tools/get-for.sh" "$R/release/get.sh" "$tmp/key.pub" "https://example.com/someone/releases" >"$out/get.sh"
asm && fail "a get.sh for an owner's URL with no repository was assembled" || { grep -q 'get.sh' "$tmp/s" && ok "a get.sh whose Releases URL has no repository: refused" || fail "one segment: $(tail -1 "$tmp/s")"; }
# verification 0.5 T3: get.sh's own version is the package's (it never installs older than that)
"$R/release/tools/get-for.sh" "$R/release/get.sh" "$tmp/key.pub" "http://127.0.0.1:$port/r" 9.9.8 >"$out/get.sh"
asm && fail "a get.sh stamped 9.9.8 was assembled with the 9.9.9 package" || { grep -q 'get.sh' "$tmp/s" && ok "a get.sh stamped with another version than the package's: refused" || fail "other stamp: $(tail -1 "$tmp/s")"; }
cp "$tmp/get.keep" "$out/get.sh"
mkdir -p "$tmp/pub2"; touch "$tmp/pub2/old"; TONATIUH_TEST=1 TONATIUH_RELEASE_PUB="$tmp/key.pub" "$R/release/assemble.sh" "$out" "$tmp/pub2" >"$tmp/s" 2>&1 &&
  fail "assembled into a folder that already held something" || { [ -e "$tmp/pub2/old" ] && [ "$(ls "$tmp/pub2")" = old ] && ok "a publish folder that is not empty: refused, untouched" || fail "non-empty folder: $(ls "$tmp/pub2")"; }
echo; [ "$failures" = 0 ] && echo "assemble: all green" || echo "assemble: $failures failed"; exit "$failures"
