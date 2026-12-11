#!/bin/bash
# tonatiuh update from 0.3.x (design §A.4): a full copy first, then the CLI's own renames, then «core -upgrade /host» (Backend:
# the data, settings, secrets, store and configuration), then start and check; on any failure, back to 0.3 with its data. The
# 0.3 side is the real 0.3.1 CLI (3b035d8), installed and then asked to update, as a user would.
GIT=$(command -v git)   # before the harness narrows PATH to its fakes
source "$(dirname "$0")/common.sh"
echo "update from 0.3"
P03=$tmp/p03
# the 0.3.1 package: its CLI, compose and site templates from git, images named as 0.3 named them
package_03() {
  rm -rf "$P03"; mkdir -p "$P03/config"
  for f in tonatiuh instalar.sh compose/compose.yml compose/compose.tftp.yml; do "$GIT" -C "$REPO" show "3b035d8:release/$f" >"$P03/${f##*/}"; done
  for s in nucleo recolector ejecutor descubridor; do "$GIT" -C "$REPO" show "3b035d8:release/sitio/$s.json" >"$P03/config/$s.json"; done
  printf 'version=0.3.1\ncommit=0\narquitecturas=amd64 arm64\n' >"$P03/version.txt"
  for a in amd64 arm64; do
    echo "image $a" | gzip >"$tmp/imagenes-$a.tar.gz"
    for s in puerta nucleo recolector ejecutor go2rtc mosquitto descubridor; do echo "tonatiuh-producto/$s:0.3.1 0"; done >"$P03/imagenes-$a.txt"
  done
  tar -C "$tmp" -cf "$P03/tonatiuh-imagenes-0.3.1.tar" imagenes-amd64.tar.gz imagenes-arm64.tar.gz
}
# the 0.4 package: the harness's, as 0.4.0
package_04() { sed -i 's/^version=.*/version=0.4.0/' "$PKG/version.txt"; sed -i 's/:0.1.0 /:0.4.0 /' "$PKG"/images-*.txt
  mv "$PKG/tonatiuh-images-0.1.0.tar" "$PKG/tonatiuh-images-0.4.0.tar"; }
# what a fake «core -upgrade» does: the renames Backend's does (enough of them for the CLI's steps), or it fails
upgrade_ok() { cat >"$STATE/upgrade.sh" <<'EOF'
#!/bin/bash
r=$1; cd "$r" || exit 1
for x in datos:data ajustes:settings almacen:store secretos:secrets ancla:anchor copias:archives agentes:agents ejecutor:executor puerta:edge; do
  [ ! -e "${x%%:*}" ] || mv "${x%%:*}" "${x#*:}"; done
for x in nucleo:core recolector:collector ejecutor:executor descubridor:discovery; do
  [ ! -e "config/${x%%:*}.json" ] || mv "config/${x%%:*}.json" "config/${x#*:}.json"
  [ ! -e "secrets/${x%%:*}" ] || mv "secrets/${x%%:*}" "secrets/${x#*:}"; done
for x in core/llave-recolector:core/collector-key core/llave-ejecutor:core/executor-key collector/llave-nucleo:collector/core-key \
  executor/llave-nucleo:executor/core-key collector/recolector.env:collector/collector.env executor/ejecutor.env:executor/executor.env \
  executor/protegidos.json:executor/protected.json go2rtc/camaras.yaml:go2rtc/cameras.yaml; do
  [ ! -e "secrets/${x%%:*}" ] || mv "secrets/${x%%:*}" "secrets/${x#*:}"; done
for f in passwd acl; do [ ! -e "agents/agentes.$f" ] || mv "agents/agentes.$f" "agents/agents.$f"; done
[ ! -e data/primer-arranque.txt ] || mv data/primer-arranque.txt data/first-run.txt
sed -i 's/"escucha"/"listen"/' config/core.json
echo upgraded >>"$r.upgraded"   # next to the root, not in it: uninstall must find the root empty
EOF
  chmod +x "$STATE/upgrade.sh"; }
upgrade_fails() { printf '#!/bin/sh\necho "upgrade: settings/connectors.json: unknown connector «x»" >&2\nexit 1\n' >"$STATE/upgrade.sh"; chmod +x "$STATE/upgrade.sh"; }
install_03() {
  setup debian-13; with_docker; package_03
  sh "$P03/tonatiuh" instalar --si --cortafuegos no "$@" >"$tmp/s03" 2>&1 || { fail "0.3.1 did not install: $(tail -3 "$tmp/s03")"; return 1; }
  echo QWERTY23 >"$ROOT/datos/primer-arranque.txt"; echo "household data" >"$ROOT/datos/operacion.db"
  package_04
}
root_snapshot() { (cd "$ROOT" && find . -printf '%p %y %m\n' | sort && find . -type f -exec sha256sum {} + | sort); }

# 1. a good update
install_03 || exit 1
[ -f "$ROOT/instalacion.json" ] && grep -q '^PUERTO_HTTPS=443$' "$ROOT/tonatiuh.env" && ok "a 0.3.1 install to update" || fail "0.3.1 layout: $(ls "$ROOT")"
upgrade_ok; : >"$LOG"
s=$(sh "$ROOT/tonatiuh" actualizar "$PKG" --si 2>&1 </dev/null); rc=$?
[ "$rc" = 0 ] && ok "the 0.3 CLI's «actualizar» hands over to 0.4's «update», which finishes" || fail "update failed ($rc): $s"
grep -q "upgraded" "$ROOT.upgraded" 2>/dev/null && grep -qE "docker run --rm --network none --user 0 .*-v $ROOT:/host:z .*tonatiuh-product/core:0.4.0 -upgrade /host" "$LOG" &&
  ok "core -upgrade /host ran from the 0.4 core image, without network" || fail "core -upgrade: $(grep -- '-upgrade' "$LOG")"
n=$(grep -nE "compose .*(down|stop)" "$LOG" | head -1 | cut -d: -f1); u=$(grep -n -- '-upgrade /host' "$LOG" | head -1 | cut -d: -f1)
[ -n "$n" ] && [ -n "$u" ] && [ "$n" -lt "$u" ] && ok "0.3 is stopped before anything is migrated" || fail "order: stop $n, upgrade $u"
b=$(ls -d "$ROOT".0.3.1-backup-*/ 2>/dev/null | head -1); b=${b%/}
[ -n "$b" ] && [ -f "$b/instalacion.json" ] && [ "$(cat "$b/datos/operacion.db")" = "household data" ] && ok "a full copy of the 0.3 tree is kept next to it" || fail "backup: ${b:-none}"
grep -q "$b" <<<"$s" && ok "and the message says where it is" || fail "message: $s"
[ -f "$ROOT/install.json" ] && [ ! -e "$ROOT/instalacion.json" ] && grep -q '^{"version": "0.4.0", "items": \[$' "$ROOT/install.json" &&
  grep -q "{\"type\": \"dir\", \"value\": \"$ROOT/data\"}" "$ROOT/install.json" && grep -q "{\"type\": \"file\", \"value\": \"$ROOT/secrets/core/collector-key\"}" "$ROOT/install.json" &&
  ! grep -qE '"(tipo|valor)"|/datos"|/secretos/|tonatiuh-producto/' "$ROOT/install.json" && grep -q '"value": "tonatiuh-product/core:0.4.0"' "$ROOT/install.json" &&
  ok "the manifest becomes install.json: keys, types, renamed paths, the new images and not the old" || fail "install.json: $(head -12 "$ROOT/install.json")"
for v in HTTPS_PORT=443 TONATIUH_VERSION=0.4.0 TONATIUH_ROOT=$ROOT NETWORK_BASE= LAN_NETWORK= TONATIUH_ENGINE=docker LIMIT=; do
  grep -q "^$v" "$ROOT/tonatiuh.env" || fail "tonatiuh.env lacks $v"; done
grep -qE '^(PUERTO_|RED_|NOMBRE|DOS_PUNTOS|LIMITAR|TONATIUH_RAIZ|TONATIUH_MOTOR)' "$ROOT/tonatiuh.env" && fail "0.3 keys left: $(cat "$ROOT/tonatiuh.env")" || ok "tonatiuh.env: rewritten with the English keys, same values"
[ -f "$ROOT/config/baked.env" ] && grep -q '^LAN_NETWORK=' "$ROOT/config/baked.env" && [ ! -e "$ROOT/config/horneado.env" ] && ok "horneado.env → baked.env" || fail "baked.env"
[ -d "$ROOT/backups" ] && [ ! -e "$ROOT/respaldos" ] && ok "respaldos/ → backups/" || fail "backups/"
grep -q '"192.0.2.10"' "$ROOT/config/core.json" && grep -q '"listen": "0.0.0.0:8080"' "$ROOT/config/core.json" && [ -f "$ROOT/config/core.json.installed" ] &&
  [ ! -e "$ROOT/config/core.json.new" ] && ok "an unedited configuration takes the 0.4 template, with this machine's values" || fail "core.json: $(ls "$ROOT/config")"
grep -q '^  core:$' "$ROOT/compose/compose.yml" && grep -q 'TONATIUH_ROOT=' "$SYS/usr/local/bin/tonatiuh" && grep -q 'tonatiuh limit$' "$SYS/etc/systemd/system/tonatiuh.service" &&
  ok "the 0.4 compose file, CLI and unit" || fail "compose/CLI/unit"
grep -q '^docker rmi tonatiuh-producto/nucleo:0.3.1$' "$LOG" && ok "the 0.3 images go once 0.4 is up" || fail "old images: $(grep rmi "$LOG")"
grep -q 'label=proyecto=tonatiuh-producto' "$LOG" && ok "and what is left with the 0.3 label (networks, volumes)" || fail "old label"
s=$(env LANG=C sh "$ROOT/tonatiuh" status 2>&1); grep -q "Tonatiuh 0.4.0 in" <<<"$s" && ok "status: 0.4.0" || fail "status: $s"
grep -q 'One-time code' <<<"$s" && grep -q 'QWERTY23' <<<"$s" && ok "the one-time code still shows (data/first-run.txt)" || fail "code: $s"
# every file and folder the manifest names is there under that name (uninstall removes by the manifest: a stale name stays behind;
# the matrix found config/*.json.instalado listed while the update had renamed them to config/*.json.installed)
missing=$(sed -n 's/^  {"type": "\(file\|dir\)", "value": "\([^"]*\)"},$/\2/p' "$ROOT/install.json" | while read -r p; do [ -e "$p" ] || echo "$p"; done)
[ -z "$missing" ] && ok "every file and folder in install.json exists under its 0.4 name" || fail "install.json names what is not there: $(tr '\n' ' ' <<<"$missing")"
echo "delete data" >"$TONATIUH_TTY"; s=$(env LANG=C sh "$ROOT/tonatiuh" uninstall --yes --delete-data 2>&1)
grep -q "Uninstalled, data included." <<<"$s" && [ ! -e "$ROOT" ] && ok "uninstalling the updated install leaves nothing" || fail "uninstall after the update: $(tail -3 <<<"$s" | tr "\n" " "); left: $(find "$ROOT" 2>/dev/null | head -5 | tr '\n' ' ')"

# 2. core -upgrade fails: back to 0.3, with its data, exactly as it was
install_03 || exit 1
before=$(root_snapshot); upgrade_fails; : >"$LOG"
s=$(sh "$ROOT/tonatiuh" actualizar "$PKG" --si 2>&1 </dev/null); rc=$?
[ "$rc" != 0 ] && grep -q "connectors.json: unknown connector" <<<"$s" && ok "a failed core -upgrade stops the update and says why" || fail "failed upgrade ($rc): $s"
[ "$(root_snapshot)" = "$before" ] && ok "the 0.3 tree is back exactly as it was (data, configuration, manifest)" || fail "tree changed: $(diff <(echo "$before") <(root_snapshot) | head -8)"
grep -q 'TONATIUH_VERSION=0.3.1' "$ROOT/tonatiuh.env" && [ "$(tail -1 "$LOG" | grep -c ' up ')" = 1 ] && ok "and 0.3.1 is started again" || fail "0.3 not restarted: $(tail -2 "$LOG")"
f=$(ls -d "$ROOT".0.4.0-failed-*/ 2>/dev/null | head -1); f=${f%/}; [ -n "$f" ] && grep -q "$f" <<<"$s" && ok "the half-migrated tree is kept aside and named" || fail "failed tree: ${f:-none}"
! grep -q '^docker rmi tonatiuh-producto' "$LOG" && ok "the 0.3 images stay" || fail "0.3 images removed"

# 3. 0.4 does not start healthy: back to 0.3 too
install_03 || exit 1
before=$(root_snapshot); upgrade_ok; touch "$STATE/up-fails"; : >"$LOG"
s=$(sh "$ROOT/tonatiuh" actualizar "$PKG" --si 2>&1 </dev/null); rc=$?
[ "$rc" != 0 ] && [ "$(root_snapshot)" = "$before" ] && grep -q 'TONATIUH_VERSION=0.3.1' "$ROOT/tonatiuh.env" && ok "0.4 unhealthy: back to 0.3 with its data" || fail "unhealthy ($rc): $s"
grep -q 'instalar --si\|install --yes' "$SYS/etc/systemd/system/tonatiuh.service" && fail "unit" || { grep -q 'tonatiuh limitar$' "$SYS/etc/systemd/system/tonatiuh.service" && ok "and the 0.3 unit is back" || fail "unit: $(grep Exec "$SYS/etc/systemd/system/tonatiuh.service")"; }

# 4. not enough disk for the copy: nothing is touched
install_03 || exit 1
before=$(root_snapshot); upgrade_ok; : >"$LOG"
s=$(TONATIUH_TEST_FREE_KB=1 sh "$ROOT/tonatiuh" actualizar "$PKG" --si 2>&1 </dev/null); rc=$?
[ "$rc" != 0 ] && grep -qiE "disk|disco" <<<"$s" && [ "$(root_snapshot)" = "$before" ] && [ -z "$(mutations)" ] && ok "without room for the copy it stops before touching anything" || fail "disk ($rc): $s"
# 5. with 0.3's firewall limit on (audit 0.4, N5): its chain, TONATIUH-PRIVADAS, and its PREROUTING jumps go; 0.4 puts its own back
install_03 --limitar si || exit 1
upgrade_ok; : >"$LOG"
s=$(sh "$ROOT/tonatiuh" actualizar "$PKG" --si 2>&1 </dev/null) || fail "update with the limit: $s"
grep -q 'iptables -t raw -X TONATIUH-PRIVADAS$' "$LOG" && grep -q 'iptables -t raw -D PREROUTING .*-j TONATIUH-PRIVADAS' "$LOG" &&
  ok "the update removes 0.3's chain TONATIUH-PRIVADAS and its jumps" || fail "0.3 chain left: $(grep -- '-t raw' "$LOG" | head -5)"
grep -q 'iptables -t raw -N TONATIUH-PRIVATE$' "$LOG" && ok "and applies 0.4's own chain right away, not at the next start (M14)" || fail "0.4 chain not applied: $(grep -- '-t raw' "$LOG" | tail -3)"
# and uninstall removes it too, in case an update left it (one done before this fix)
echo "delete data" >"$TONATIUH_TTY"; : >"$LOG"; env LANG=C sh "$ROOT/tonatiuh" uninstall --yes --delete-data >/dev/null 2>&1
grep -q 'iptables -t raw -X TONATIUH-PRIVADAS$' "$LOG" && grep -q 'iptables -t raw -X TONATIUH-PRIVATE$' "$LOG" &&
  ok "uninstall removes both chains, 0.4's and an orphan 0.3 one" || fail "uninstall chains: $(grep -- '-t raw -X' "$LOG")"
# 6. killed halfway through, then run again (audit 0.4, M8): the rerun restores the ORIGINAL copy of 0.3, says which, and updates from it
install_03 || exit 1
cat >"$STATE/upgrade.sh" <<'K'
#!/bin/bash
cd "$1" && mv datos data && kill -9 $PPID   # a power cut in the middle of the migration
K
chmod +x "$STATE/upgrade.sh"; sh "$ROOT/tonatiuh" actualizar "$PKG" --si >/dev/null 2>&1 </dev/null
first=$(ls -d "$ROOT".0.3.1-backup-*/ 2>/dev/null | head -1); first=${first%/}
[ -n "$first" ] && [ -d "$ROOT/data" ] && [ ! -e "$ROOT/datos" ] && ok "(the cut left a half-migrated tree and the copy $first)" || fail "the cut did not happen as staged: $(ls "$ROOT")"
upgrade_ok; s=$(sh "$ROOT/tonatiuh" actualizar "$PKG" --si 2>&1 </dev/null); rc=$?
grep -qiE "interrupted|interrump" <<<"$s" && grep -qF "$first" <<<"$s" && ok "the rerun says an update was interrupted and restores the original copy, by name" || fail "rerun message: $s"
f=$(ls -d "$ROOT".0.4.0-failed-*/ 2>/dev/null | head -1); f=${f%/}; [ -n "$f" ] && grep -qF "$f" <<<"$s" && ok "and names where the half-migrated tree went" || fail "failed tree: ${f:-none}"
[ "$rc" = 0 ] && [ "$(cat "$ROOT/data/operacion.db" 2>/dev/null || cat "$ROOT/data/operations.db" 2>/dev/null)" = "household data" ] && grep -q 'TONATIUH_VERSION=0.4.0' "$ROOT/tonatiuh.env" &&
  ok "then it updates from the clean 0.3 tree, with its data" || fail "rerun ($rc): $(tail -3 <<<"$s")"
[ -z "$(ls -A "$(dirname "$ROOT")" | grep -F "$(basename "$ROOT").update-state")" ] && ok "and leaves no state behind once it succeeded" || fail "state left: $(ls "$(dirname "$ROOT")")"

# 7. rollback when 0.3 does not start again (M16): it says so, it does not claim success
install_03 || exit 1
upgrade_fails; touch "$STATE/up-fails"; : >"$LOG"
s=$(sh "$ROOT/tonatiuh" actualizar "$PKG" --si 2>&1 </dev/null)
grep -qiE "did not start again|no volvió a arrancar" <<<"$s" && grep -q "tonatiuh recuperar" <<<"$s" && ok "a rollback whose 0.3 does not start says so, and what to run (0.3's own command)" || fail "rollback start: $s"

# 8. what a rollback leaves (M17): 0.4's images are unloaded and the Pi's first-run note gets its 0.3 name back
install_03 || exit 1
mkdir -p "$SYS/boot/firmware"; echo code >"$SYS/boot/firmware/tonatiuh-primer-arranque.txt"
upgrade_ok; touch "$STATE/up-fails"; : >"$LOG"
sh "$ROOT/tonatiuh" actualizar "$PKG" --si >/dev/null 2>&1 </dev/null
grep -q '^docker rmi tonatiuh-product/core:0.4.0$' "$LOG" && ok "a rollback unloads 0.4's images" || fail "0.4 images left: $(grep rmi "$LOG")"
[ -f "$SYS/boot/firmware/tonatiuh-primer-arranque.txt" ] && [ ! -e "$SYS/boot/firmware/tonatiuh-first-run.txt" ] && ok "and gives the first-run note its 0.3 name back" || fail "note: $(ls "$SYS/boot/firmware")"

# 9. the disk check counts the series migration and the images (M15)
install_03 || exit 1
head -c 4000000 /dev/zero >"$ROOT/datos/series.db"
used=$(du -sk "$ROOT" | cut -f1); before=$(root_snapshot); upgrade_ok; : >"$LOG"
s=$(TONATIUH_TEST_FREE_KB=$((used * 2 + 102400 + 100)) sh "$ROOT/tonatiuh" actualizar "$PKG" --si 2>&1 </dev/null); rc=$?
[ "$rc" != 0 ] && grep -qiE "disk|disco" <<<"$s" && [ "$(root_snapshot)" = "$before" ] && ok "room for the copy but not for the series migration: it stops before touching anything" || fail "disk with series ($rc): $s"

finish "update from 0.3"
