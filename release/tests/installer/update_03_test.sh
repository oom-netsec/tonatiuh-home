#!/bin/bash
# tonatiuh update from 0.3.x (design §A.4): a full copy first, then the CLI's own renames, then «core -upgrade /host» (Backend:
# the data, settings, secrets, store and configuration), then start and check; on any failure, back to 0.3 with its data. The
# 0.3 side is the real 0.3.1 CLI (635e95c), installed and then asked to update, as a user would.
GIT=$(command -v git)   # before the harness narrows PATH to its fakes
source "$(dirname "$0")/common.sh"
echo "update from 0.3"
P03=$tmp/p03
# the 0.3.1 package: its CLI, compose and site templates from git, images named as 0.3 named them
package_03() {
  rm -rf "$P03"; mkdir -p "$P03/config"
  for f in tonatiuh instalar.sh compose/compose.yml compose/compose.tftp.yml; do "$GIT" -C "$REPO" show "635e95c:release/$f" >"$P03/${f##*/}"; done
  for s in nucleo recolector ejecutor descubridor; do "$GIT" -C "$REPO" show "635e95c:release/sitio/$s.json" >"$P03/config/$s.json"; done
  printf 'version=0.3.1\ncommit=0\narquitecturas=amd64 arm64\n' >"$P03/version.txt"
  for a in amd64 arm64; do
    echo "image $a" | gzip >"$tmp/imagenes-$a.tar.gz"
    for s in puerta nucleo recolector ejecutor go2rtc mosquitto descubridor; do echo "tonatiuh-producto/$s:0.3.1 0"; done >"$P03/imagenes-$a.txt"
  done
  tar -C "$tmp" -cf "$P03/tonatiuh-imagenes-0.3.1.tar" imagenes-amd64.tar.gz imagenes-arm64.tar.gz
}
# the 0.4 package: the harness's, as 0.4.0
package_04() { sed -i 's/^version=.*/version=0.4.0/' "$PKG/version.txt"; sed -i 's/:0.1.0 /:0.4.0 /' "$PKG"/images-*.txt
  mv "$PKG/tonatiuh-images-0.1.0.tar" "$PKG/tonatiuh-images-0.4.0.tar"; resum "$PKG"; }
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
u=$(grep -n ' up -d --wait' "$LOG" | tail -1 | cut -d: -f1); r=$(grep -n '^docker rmi tonatiuh-producto/nucleo:0.3.1$' "$LOG" | head -1 | cut -d: -f1)
[ -n "$r" ] && [ -n "$u" ] && [ "$r" -gt "$u" ] && ok "the 0.3 images go once 0.4 is up" || fail "old images (up $u, rmi $r): $(grep rmi "$LOG")"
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
before=$(root_snapshot); wrapper=$(cat "$SYS/usr/local/bin/tonatiuh"); upgrade_ok; touch "$STATE/up-fails"; : >"$LOG"
s=$(sh "$ROOT/tonatiuh" actualizar "$PKG" --si 2>&1 </dev/null); rc=$?
[ "$rc" != 0 ] && [ "$(root_snapshot)" = "$before" ] && grep -q 'TONATIUH_VERSION=0.3.1' "$ROOT/tonatiuh.env" && ok "0.4 unhealthy: back to 0.3 with its data" || fail "unhealthy ($rc): $s"
[ "$(cat "$SYS/usr/local/bin/tonatiuh")" = "$wrapper" ] && ok "and 0.3's /usr/local/bin/tonatiuh is back (M9)" || fail "wrapper: $(cat "$SYS/usr/local/bin/tonatiuh")"
awk '/ up /{u++; next} u == 1 && / down$/{d=1} END{exit !(u == 2 && d)}' "$LOG" && ok "what 0.4 started is brought down before 0.3 starts again (M9)" || fail "no down between the ups: $(grep -E ' (up|down)' "$LOG")"
! grep -q '^docker rmi tonatiuh-producto' "$LOG" && ok "0.3's images stay while 0.4 is not healthy (M9)" || fail "0.3 images removed: $(grep rmi "$LOG")"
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
[ ! -e "$ROOT.update-state" ] && ok "and leaves no state behind once it succeeded" || fail "state left: $(ls "$(dirname "$ROOT")")"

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

# 10. a cut during 0.4's start (audit 0.4, VM1 and VM3), at the start itself and in the tail after it: 0.4 runs after the reboot.
# A rerun finishes what the cut left (0.4's firewall chain, 0.3's images, the outside copies, where the 0.3 copy is) and a later
# update keeps the data written since: it never puts the old 0.3 copy back.
package_041() { rm -rf "$tmp/p041"; cp -r "$PKG" "$tmp/p041"; sed -i 's/^version=.*/version=0.4.1/' "$tmp/p041/version.txt"; sed -i 's/:0.4.0 /:0.4.1 /' "$tmp/p041"/images-*.txt
  mv "$tmp/p041/tonatiuh-images-0.4.0.tar" "$tmp/p041/tonatiuh-images-0.4.1.tar"; resum "$tmp/p041"; }
install_03 || exit 1
upgrade_ok; : >"$LOG"; sh "$ROOT/tonatiuh" actualizar "$PKG" --si >/dev/null 2>&1 </dev/null
up=$(grep '^docker ' "$LOG" | grep -n ' up -d --wait' | head -1 | cut -d: -f1)   # the docker call that starts 0.4
for cut in "$up" "$((up + 1))"; do
  install_03 --limitar si || exit 1
  upgrade_ok; echo "$cut" >"$STATE/cut"; rm -f "$STATE/count"
  setsid -w sh "$ROOT/tonatiuh" actualizar "$PKG" --si >/dev/null 2>&1 </dev/null; rm -f "$STATE/cut"
  b=$(ls -d "$ROOT".0.3.1-backup-*/ 2>/dev/null | head -1); b=${b%/}
  grep -q 'TONATIUH_VERSION=0.4.0' "$ROOT/tonatiuh.env" && [ -n "$b" ] && ok "(cut at docker call $cut: 0.4 in place, the copy $b)" || { fail "cut $cut not staged: $(ls "$(dirname "$ROOT")")"; continue; }
  echo "three weeks of 0.4 data" >"$ROOT/data/operacion.db"   # 0.4 ran since the reboot
  : >"$LOG"; s=$(sh "$ROOT/tonatiuh" update "$PKG" --yes 2>&1 </dev/null); rc=$?
  [ "$rc" = 0 ] && grep -q 'iptables -t raw -N TONATIUH-PRIVATE$' "$LOG" && ok "cut $cut: the rerun applies 0.4's firewall chain" || fail "cut $cut: rerun ($rc) chain: $s"
  ! grep -q '"value": "tonatiuh-producto/' "$ROOT/install.json" && grep -q '^docker rmi tonatiuh-producto/' "$LOG" && ok "cut $cut: and removes 0.3's images, from the engine and the manifest" || fail "cut $cut: 0.3 images: $(grep -c tonatiuh-producto "$ROOT/install.json")"
  [ -z "$(ls "$b".*.03 2>/dev/null)" ] && grep -qF "$b" <<<"$s" && ok "cut $cut: clears the outside copies and says where the 0.3 copy is" || fail "cut $cut: $(ls "$b".*.03 2>/dev/null) / $s"
  [ "$(cat "$ROOT/data/operacion.db")" = "three weeks of 0.4 data" ] && [ -z "$(ls -d "$ROOT".*-failed-* 2>/dev/null)" ] &&
    ok "cut $cut: it keeps the data written since, it does not put the 0.3 copy back" || fail "cut $cut: data: $(cat "$ROOT/data/operacion.db")"
  package_041
  s=$(sh "$ROOT/tonatiuh" update "$tmp/p041" --yes 2>&1 </dev/null); rc=$?
  [ "$rc" = 0 ] && [ "$(cat "$ROOT/data/operacion.db")" = "three weeks of 0.4 data" ] && grep -q 'TONATIUH_VERSION=0.4.1' "$ROOT/tonatiuh.env" &&
    ok "cut $cut: weeks later, 0.4.1 updates the live data, never the old 0.3 copy" || fail "cut $cut: update to 0.4.1 ($rc): $(cat "$ROOT/data/operacion.db"); $s"
done

# 10b. a cut as the new unit goes in (its systemctl daemon-reload): tonatiuh.env, the compose file, the CLI and the unit are already
# 0.4's, so a reboot runs 0.4; update-finish was not written yet. A later update keeps the data written since (verification 0.5 VT3)
install_03 || exit 1
upgrade_ok; fake systemctl '[ "$1" != daemon-reload ] || [ ! -f "$STATE/cut-reload" ] || { rm -f "$STATE/cut-reload"; kill -9 -- "-$(cut -d" " -f5 /proc/$$/stat)"; }
case "$1" in is-enabled) grep -qx "$3" "$STATE/enabled" 2>/dev/null; exit;; enable) echo "$3" >>"$STATE/enabled";; is-active) exit 3;; esac; exit 0'
touch "$STATE/cut-reload"; setsid -w sh "$ROOT/tonatiuh" actualizar "$PKG" --si >/dev/null 2>&1 </dev/null
b=$(ls -d "$ROOT".0.3.1-backup-*/ 2>/dev/null | head -1); b=${b%/}
[ ! -e "$STATE/cut-reload" ] && [ -f "$ROOT.update-state" ] && [ ! -e "$ROOT.update-finish" ] && grep -q 'TONATIUH_VERSION=0.4.0' "$ROOT/tonatiuh.env" &&
  ok "(cut at the new unit's daemon-reload: 0.4 on disk, update-state left, no update-finish)" || fail "unit cut not staged: $(ls "$(dirname "$ROOT")")"
echo "three weeks of 0.4 data" >"$ROOT/data/operacion.db"   # 0.4 ran since the reboot
package_041; s=$(sh "$ROOT/tonatiuh" update "$tmp/p041" --yes 2>&1 </dev/null); rc=$?
[ "$rc" = 0 ] && [ "$(cat "$ROOT/data/operacion.db" 2>/dev/null)" = "three weeks of 0.4 data" ] && [ -z "$(ls -d "$ROOT".*-failed-* 2>/dev/null)" ] &&
  grep -q 'TONATIUH_VERSION=0.4.1' "$ROOT/tonatiuh.env" && ok "cut at the unit: weeks later, 0.4.1 updates the live data, never the old 0.3 copy" ||
  fail "cut at the unit ($rc): $(cat "$ROOT/data/operacion.db" 2>/dev/null); $(ls -d "$ROOT".*-failed-* 2>/dev/null); $s"
[ -n "$b" ] && [ -d "$b" ] && [ -z "$(ls "$b".*.03 2>/dev/null)" ] && grep -qF "$b" <<<"$s" && ok "cut at the unit: the 0.3 copy stays, named, and the outside copies go" || fail "cut at the unit, copy: $(ls -d "$b"* 2>/dev/null)"

# 10c. a cut after tonatiuh.env names 0.4 but before the configuration is baked and the 0.4 unit written (verification 0.5b XT4), then
# the same package again: the update finishes as decided and also bakes 0.4's configuration and writes its unit
install_03 || exit 1
upgrade_ok; touch "$STATE/cut-bake"
fake sha256sum '[ -f "$STATE/cut-bake" ] && grep -q "^TONATIUH_VERSION=0.4.0$" "$TONATIUH_RAIZ/tonatiuh.env" 2>/dev/null && { rm -f "$STATE/cut-bake"; kill -9 -- "-$(cut -d" " -f5 /proc/$$/stat)"; }
exec '"$BASE"'/sha256sum "$@"'
setsid -w sh "$ROOT/tonatiuh" actualizar "$PKG" --si >/dev/null 2>&1 </dev/null; rm -f "$FAKES/sha256sum"
[ ! -e "$STATE/cut-bake" ] && grep -q 'TONATIUH_VERSION=0.4.0' "$ROOT/tonatiuh.env" && grep -q 'tonatiuh limitar$' "$SYS/etc/systemd/system/tonatiuh.service" &&
  ok "(cut at the bake: tonatiuh.env names 0.4.0, the 0.3 unit still in place)" || fail "bake cut not staged: $(grep Exec "$SYS/etc/systemd/system/tonatiuh.service")"
s=$(sh "$ROOT/tonatiuh" update "$PKG" --yes 2>&1 </dev/null); rc=$?
[ "$rc" = 0 ] && grep -q 'tonatiuh limit$' "$SYS/etc/systemd/system/tonatiuh.service" && grep -q '"timezone"' "$ROOT/config/core.json" &&
  [ "$(cat "$ROOT/data/operacion.db")" = "household data" ] && ok "the same package again: finishes, with 0.4's unit and configuration, the data kept" ||
  fail "after the bake cut ($rc): $(grep Exec "$SYS/etc/systemd/system/tonatiuh.service"); $(grep -c timezone "$ROOT/config/core.json"); $s"

# 11. an update cut halfway, then the root uninstalled and 0.4 installed fresh (VM1): the leftover state file is not this
# install's; it is discarded with a notice naming the 0.3 copy, and the update goes on from the fresh install
install_03 || exit 1
printf '#!/bin/bash\ncd "$1" && mv datos data && kill -9 $PPID\n' >"$STATE/upgrade.sh"; chmod +x "$STATE/upgrade.sh"
sh "$ROOT/tonatiuh" actualizar "$PKG" --si >/dev/null 2>&1 </dev/null
b=$(ls -d "$ROOT".0.3.1-backup-*/ 2>/dev/null | head -1); b=${b%/}
[ -f "$ROOT.update-state" ] && [ -n "$b" ] && ok "(the cut left $ROOT.update-state and the copy $b)" || fail "cut not staged"
rm -rf "$ROOT" "$SYS/etc/systemd/system/tonatiuh.service" "$SYS/usr/local/bin/tonatiuh"; : >"$STATE/enabled"   # an uninstall leaves both
tonatiuh install --yes --firewall no >"$tmp/s" 2>&1 || fail "fresh install: $(tail -3 "$tmp/s")"
echo "fresh install data" >"$ROOT/data/operations.db"; package_041; upgrade_ok
s=$(sh "$ROOT/tonatiuh" update "$tmp/p041" --yes 2>&1 </dev/null); rc=$?
[ "$rc" = 0 ] && [ "$(cat "$ROOT/data/operations.db")" = "fresh install data" ] && [ ! -e "$ROOT/datos" ] && [ -z "$(ls -d "$ROOT".*-failed-* 2>/dev/null)" ] &&
  ok "a stale state file never puts the 0.3 copy over a fresh install" || fail "stale state ($rc): $(ls "$ROOT"); $s"
grep -qF "$ROOT.update-state" <<<"$s" && grep -qF "$b" <<<"$s" && [ ! -e "$ROOT.update-state" ] && [ -d "$b" ] &&
  ok "it says what it discarded and where the 0.3 copy is, which stays" || fail "notice: $s"

# 12. Ctrl-C or TERM in the middle of the migration (M8, VM4): back to 0.3 at once, byte for byte, no state left
install_03 || exit 1
before=$(root_snapshot)
printf '#!/bin/bash\ncd "$1" && mv datos data && kill -TERM $PPID\n' >"$STATE/upgrade.sh"; chmod +x "$STATE/upgrade.sh"
s=$(sh "$ROOT/tonatiuh" actualizar "$PKG" --si 2>&1 </dev/null); rc=$?
[ "$rc" != 0 ] && grep -q interrupted <<<"$s" && [ "$(root_snapshot)" = "$before" ] && [ ! -e "$ROOT.update-state" ] &&
  ok "a TERM during the migration rolls back to 0.3 at once" || fail "TERM ($rc): $s; $(ls "$ROOT")"

# 13. the copy's name never meets an earlier one (M18, VM4): with an older copy of the same second, the update goes ahead and leaves it alone
install_03 || exit 1
fake date 'case "$1" in +%Y%m%d-%H%M%S) echo 20261211-120000;; *) exec '"$BASE"'/date "$@";; esac'
mkdir "$ROOT.0.3.1-backup-20261211-120000"; echo earlier >"$ROOT.0.3.1-backup-20261211-120000/mark"; upgrade_ok
s=$(sh "$ROOT/tonatiuh" actualizar "$PKG" --si 2>&1 </dev/null); rc=$?; rm -f "$FAKES/date"
[ "$rc" = 0 ] && [ "$(ls -A "$ROOT.0.3.1-backup-20261211-120000")" = mark ] && ok "an earlier copy with the same timestamp neither blocks the update nor is touched" || fail "same name ($rc): $s"

# 14. 0.3's default uninstall keeps the data under instalacion.json, with no tonatiuh.env (verification 0.5b XT2): this version
# neither installs over it nor calls it installed; it says what to do, and doing that (0.3.1 again over its data, then update) keeps the data
install_03 || exit 1
sh "$ROOT/tonatiuh" desinstalar --si >"$tmp/s" 2>&1 </dev/null || fail "0.3.1's uninstall: $(tail -2 "$tmp/s")"
[ -f "$ROOT/instalacion.json" ] && [ ! -e "$ROOT/tonatiuh.env" ] && [ "$(cat "$ROOT/datos/operacion.db")" = "household data" ] || fail "(0.3.1's uninstall did not keep its data)"
before=$(root_snapshot)
s=$(LANG=C.UTF-8 tonatiuh install --yes --firewall no 2>&1 </dev/null); rc=$?
[ "$rc" != 0 ] && grep -q 'data a 0.3 uninstall kept' <<<"$s" && grep -q 'install 0.3.1 again' <<<"$s" && ! grep -q 'already installed' <<<"$s" &&
  [ "$(root_snapshot)" = "$before" ] && ok "install over 0.3's kept data: refused, touching nothing, saying to install 0.3.1 again and then update" || fail "install over 0.3 kept data ($rc): $s"
sh "$P03/tonatiuh" instalar --si --cortafuegos no >"$tmp/s" 2>&1 </dev/null && upgrade_ok &&
  s=$(sh "$ROOT/tonatiuh" actualizar "$PKG" --si 2>&1 </dev/null) && grep -q 'TONATIUH_VERSION=0.4.0' "$ROOT/tonatiuh.env" &&
  [ "$(cat "$ROOT/data/operacion.db")" = "household data" ] && ok "and doing that: 0.3.1 installed again over its data, then updated, the data kept" || fail "the way out: $s"

finish "update from 0.3"
