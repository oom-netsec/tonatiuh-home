#!/bin/bash
# Verification 0.5b XT1: an installation begun at 0.1.0 or 0.2.0 never got the manifest's «done» record (0.3.0 began writing it),
# and neither 0.3's «actualizar» nor 0.4.0's migration adds one. Such a root, live at 0.4.0, is still installed: «tonatiuh install»
# refuses it and get.sh updates it, never a fresh install over it. Every step is the real CLI of its version, from git, as a user
# would have run it: 0.1.0 (5ea52b6) or 0.2.0 (2e97b0f) installs, its «actualizar» goes to 0.3.1 (635e95c), and 0.3.1's to 0.4.0
# (a7ea549). This tree's CLI is the package after those.
GIT=$(command -v git); PY=$(command -v python3); CURL=$(command -v curl)   # before the harness narrows PATH to its fakes
source "$(dirname "$0")/common.sh"
echo "a live root begun before 0.3"
# old_package <dir> <commit> <version>: a package of that version from git, its images named as that version named them
old_package() {
  rm -rf "$1"; mkdir -p "$1/config"
  local site=site c=core:core,collector:collector,executor:executor,discovery:discovery i=tonatiuh-product a=architectures
  case $3 in 0.[0-3].*) site=sitio c=nucleo:nucleo,recolector:recolector,ejecutor:ejecutor,descubridor:descubridor i=tonatiuh-producto a=arquitecturas ;; esac
  for f in tonatiuh compose/compose.yml compose/compose.tftp.yml; do "$GIT" -C "$REPO" show "$2:release/$f" >"$1/${f##*/}"; done
  for x in instalar.sh install.sh; do "$GIT" -C "$REPO" show "$2:release/$x" >"$1/$x" 2>/dev/null || rm -f "$1/$x"; done
  for s in ${c//,/ }; do "$GIT" -C "$REPO" show "$2:release/$site/${s%%:*}.json" >"$1/config/${s#*:}.json"; done
  printf 'version=%s\ncommit=0\n%s=amd64 arm64\n' "$3" "$a" >"$1/version.txt"
  for r in amd64 arm64; do
    echo "image $r" | gzip >"$tmp/images-$r.tar.gz"; cp "$tmp/images-$r.tar.gz" "$tmp/imagenes-$r.tar.gz"
    for s in puerta:edge nucleo:core recolector:collector ejecutor:executor go2rtc:go2rtc mosquitto:mosquitto descubridor:discovery; do
      [ "$i" = tonatiuh-producto ] && echo "$i/${s%%:*}:$3 0" || echo "$i/${s#*:}:$3 0"; done >"$1/$([ "$i" = tonatiuh-producto ] && echo imagenes || echo images)-$r.txt"
  done
  if [ "$i" = tonatiuh-producto ]; then tar -C "$tmp" -cf "$1/tonatiuh-imagenes-$3.tar" imagenes-amd64.tar.gz imagenes-arm64.tar.gz
  else tar -C "$tmp" -cf "$1/tonatiuh-images-$3.tar" images-amd64.tar.gz images-arm64.tar.gz; fi
}
relabel() { # <version>: the harness's package (this tree's CLI) as that version
  local o; o=$(sed -n 's/^version=//p' "$PKG/version.txt")
  sed -i "s/^version=.*/version=$1/" "$PKG/version.txt"; sed -i "s/:$o /:$1 /" "$PKG"/images-*.txt
  mv "$PKG/tonatiuh-images-$o.tar" "$PKG/tonatiuh-images-$1.tar"; resum "$PKG"
}
finished() { grep -q '"type": "done", "value": "complete"' "$ROOT/install.json"; }
live_at_04() { # <commit> <version>: installed by that version, then updated by its own CLI to 0.3.1 and by 0.3.1's to 0.4.0
  setup debian-13; with_docker; relabel 0.5.0
  old_package "$tmp/old" "$1" "$2"; old_package "$tmp/p03" 635e95c 0.3.1; old_package "$tmp/p04" a7ea549 0.4.0
  sh "$tmp/old/tonatiuh" instalar --si --cortafuegos no >"$tmp/s" 2>&1 </dev/null || { fail "$2 did not install: $(tail -2 "$tmp/s")"; return 1; }
  grep -q "^{\"version\": \"$2\", \"cosas\": \[$" "$ROOT/instalacion.json" && ! grep -q '"tipo": "fin"' "$ROOT/instalacion.json" ||
    { fail "(the $2 manifest is not what $2 wrote)"; return 1; }
  echo "household data" >"$ROOT/datos/operacion.db"
  echo s >"$TONATIUH_TTY"; sh "$ROOT/tonatiuh" actualizar "$tmp/p03" >"$tmp/s" 2>&1 </dev/null || { fail "$2 → 0.3.1: $(tail -2 "$tmp/s")"; return 1; }
  : >"$TONATIUH_TTY"
  sh "$ROOT/tonatiuh" actualizar "$tmp/p04" --si >"$tmp/s" 2>&1 </dev/null || { fail "0.3.1 → 0.4.0: $(tail -2 "$tmp/s")"; return 1; }
  [ -f "$ROOT/install.json" ] && ! finished && grep -q '^TONATIUH_VERSION=0.4.0$' "$ROOT/tonatiuh.env" &&
    ok "(begun at $2, live at 0.4.0, and its install.json has no «done» record)" || { fail "(the $2 root at 0.4.0: $(tail -2 "$tmp/s"))"; return 1; }
}

for x in 5ea52b6:0.1.0 2e97b0f:0.2.0; do
  c=${x%%:*} v=${x#*:}
  live_at_04 "$c" "$v" || continue
  : >"$LOG"
  s=$(LANG=C.UTF-8 sh "$PKG/install.sh" --yes --firewall no 2>&1 </dev/null); rc=$?
  [ "$rc" != 0 ] && grep -q 'already installed' <<<"$s" && grep -q '^TONATIUH_VERSION=0.4.0$' "$ROOT/tonatiuh.env" && ! grep -q ' up -d' "$LOG" &&
    ok "begun at $v: 0.5's install refuses it, «already installed», and touches nothing" || fail "begun at $v, install ($rc): $(tail -2 <<<"$s")"
done

# get.sh over that root: a signed Release 0.5.0 of the harness's package, over local http, as get_after_uninstall_test.sh does
ssh-keygen -q -t ed25519 -N '' -C test -f "$tmp/key"
rel=$tmp/www/r/download/v0.5.0; mkdir -p "$rel"
cp -r "$PKG" "$tmp/0.5.0"; tar -C "$tmp" -czf "$rel/tonatiuh-0.5.0.tar.gz" 0.5.0; (cd "$rel" && sha256sum tonatiuh-0.5.0.tar.gz >SHA256SUMS)
for f in tonatiuh-0.5.0.tar.gz SHA256SUMS; do ssh-keygen -q -Y sign -f "$tmp/key" -n tonatiuh-release "$rel/$f"; done
mkdir -p "$tmp/www/r/latest"; cp -r "$rel" "$tmp/www/r/latest/download"
port=$("$PY" -I -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])')
(cd "$tmp/www" && exec "$PY" -I -m http.server --bind 127.0.0.1 "$port" >/dev/null 2>&1) & srv=$!
trap 'kill "$srv" 2>/dev/null; chmod -R u+w "$tmp" 2>/dev/null; rm -rf "$tmp"' EXIT
for _ in $(seq 50); do "$CURL" -fs "http://127.0.0.1:$port/r/latest/download/SHA256SUMS" >/dev/null && break; sleep 0.1; done
"$REPO/release/tools/get-for.sh" "$REPO/release/get.sh" "$tmp/key.pub" "http://127.0.0.1:$port/r" 0.5.0 >"$tmp/get.sh" || fail "get-for.sh failed"
get() { s=$(LANG=C.UTF-8 TONATIUH_ROOT=$ROOT sh "$tmp/get.sh" --yes --firewall no 2>&1 </dev/null); rc=$?; }

live_at_04 2e97b0f 0.2.0
# get.sh downloads for real (setup put a fake curl back), and runs as root
printf '#!/bin/sh\nexec %s "$@"\n' "$CURL" >"$FAKES/curl"; fake id '[ "$1" = -u ] && echo 0 || exec /usr/bin/id "$@"'
get
[ "$rc" = 0 ] && grep -q 'Updated to 0.5.0' <<<"$s" && ! grep -q 'Ready: https://' <<<"$s" && grep -q '^TONATIUH_VERSION=0.5.0$' "$ROOT/tonatiuh.env" &&
  [ "$(cat "$ROOT/datos/operacion.db")" = "household data" ] &&
  ok "begun at 0.2.0, live at 0.4.0: get.sh updates it with the package's CLI, never install.sh, and the data stays" || fail "get.sh over it ($rc): $(tail -3 <<<"$s")"
finished && ok "and the update leaves the «done» record it never had" || fail "no «done» record after the update: $(tail -3 "$ROOT/install.json")"
get
[ "$rc" = 0 ] && grep -q 'up to date' <<<"$s" && ok "get.sh again: up to date" || fail "get.sh again ($rc): $(tail -2 <<<"$s")"
finish "a live root begun before 0.3"
