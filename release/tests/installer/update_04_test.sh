#!/bin/bash
# Audit 0.4, M19: an update between 0.4 versions whose new core migrates a database and then does not start healthy goes back
# with the databases as they were, not only the files.
source "$(dirname "$0")/common.sh"
echo "update within 0.4"
setup debian-13; with_docker
tonatiuh install --yes --firewall no >"$tmp/s" 2>&1 || { fail "install failed"; cat "$tmp/s"; }
echo "before" >"$ROOT/data/operations.db"
cp -r "$PKG" "$tmp/new"; sed -i 's/^version=.*/version=0.1.1/' "$tmp/new/version.txt"; sed -i 's/:0.1.0 /:0.1.1 /' "$tmp/new"/images-*.txt
mv "$tmp/new/tonatiuh-images-0.1.0.tar" "$tmp/new/tonatiuh-images-0.1.1.tar"
resum "$tmp/new"
touch "$STATE/up-fails"; echo "$ROOT/data/operations.db" >"$STATE/up-touches"; : >"$LOG"
s=$(sh "$ROOT/tonatiuh" update "$tmp/new" --yes 2>&1 </dev/null); rc=$?
[ "$rc" != 0 ] && grep -q 'TONATIUH_VERSION=0.1.0' "$ROOT/tonatiuh.env" && ok "an unhealthy 0.1.1 goes back to 0.1.0" || fail "rollback ($rc): $s"
[ "$(cat "$ROOT/data/operations.db")" = before ] && ok "with the database as it was before the new core touched it" || fail "database: $(cat "$ROOT/data/operations.db")"
grep -nE "compose .*(down|stop)" "$LOG" | head -1 | grep -q . && ok "it stops the old version before saving the databases" || fail "no stop before saving: $(head -5 "$LOG")"

# VM2: the databases cannot be saved (the disk fills up): no partial copy left, the old version running again, and it says why
rm -f "$STATE/up-fails" "$STATE/up-touches"; echo "before" >"$ROOT/data/operations.db"
printf '#!/bin/bash\ncase "${*: -1}" in *.before-*) echo "cp: No space left on device" >&2; exit 1;; esac\nexec %s/cp "$@"\n' "$BASE" >"$FAKES/cp"; chmod +x "$FAKES/cp"
: >"$LOG"; s=$(sh "$ROOT/tonatiuh" update "$tmp/new" --yes 2>&1 </dev/null); rc=$?; rm -f "$FAKES/cp"
[ "$rc" != 0 ] && grep -q 'TONATIUH_VERSION=0.1.0' "$ROOT/tonatiuh.env" && ! compgen -G "$ROOT/data/.before-*" >/dev/null &&
  ok "a failed database save leaves no partial copy and changes nothing" || fail "db save ($rc): $(ls -A "$ROOT/data"); $s"
[ "$(tail -1 "$LOG" | grep -c ' up ')" = 1 ] && grep -qiE "databases|bases de datos" <<<"$s" && ok "the old version is started again, and it says why" || fail "not restarted: $(tail -2 "$LOG"); $s"

# audit 0.5 T9: TERM while the new images load (the old version already stopped) goes back at once: the old version up again, the
# files and the databases as they were, nothing of the update left
echo "before" >"$ROOT/data/operations.db"; touch "$STATE/load-term"; : >"$LOG"
s=$(sh "$ROOT/tonatiuh" update "$tmp/new" --yes 2>&1 </dev/null); rc=$?
[ "$rc" != 0 ] && [ ! -e "$STATE/load-term" ] && grep -q 'TONATIUH_VERSION=0.1.0' "$ROOT/tonatiuh.env" && [ "$(grep -c ' down' "$LOG")" -ge 1 ] && tail -1 "$LOG" | grep -q ' up ' &&
  ok "killed while the images load: the old version is up again" || fail "killed during load ($rc): $(tail -3 "$LOG"); $s"
[ -z "$(find "$ROOT" "$SYS/etc" -name '*.previous')" ] && ! compgen -G "$ROOT/data/.before-*" >/dev/null && [ "$(cat "$ROOT/data/operations.db")" = before ] &&
  ok "and the saved files and databases are put back, none left over" || fail "left over: $(find "$ROOT" "$SYS/etc" -name '*.previous'; ls -A "$ROOT/data")"
touch "$STATE/down-term"; : >"$LOG"
s=$(sh "$ROOT/tonatiuh" update "$tmp/new" --yes 2>&1 </dev/null); rc=$?
[ "$rc" != 0 ] && [ ! -e "$STATE/down-term" ] && grep -q 'TONATIUH_VERSION=0.1.0' "$ROOT/tonatiuh.env" && tail -1 "$LOG" | grep -q ' up ' &&
  [ -z "$(find "$ROOT" "$SYS/etc" -name '*.previous')" ] && ! compgen -G "$ROOT/data/.before-*" >/dev/null &&
  ok "killed as it stops the old version, before the databases are saved: the old version is up again, nothing left over" || fail "killed at down ($rc): $(tail -2 "$LOG"); $(find "$ROOT" -name '*.previous'); $s"
echo "before" >"$ROOT/data/operations.db"; touch "$STATE/up-term" "$STATE/up-fails"; echo "$ROOT/data/operations.db" >"$STATE/up-touches"; : >"$LOG"
s=$(sh "$ROOT/tonatiuh" update "$tmp/new" --yes 2>&1 </dev/null); rc=$?; rm -f "$STATE/up-touches" "$STATE/up-fails"
[ "$rc" != 0 ] && [ ! -e "$STATE/up-term" ] && grep -q 'TONATIUH_VERSION=0.1.0' "$ROOT/tonatiuh.env" && tail -1 "$LOG" | grep -q ' up ' &&
  [ -z "$(find "$ROOT" "$SYS/etc" -name '*.previous')" ] && [ "$(cat "$ROOT/data/operations.db")" = before ] &&
  ok "killed as the new version starts (the files already replaced): all of the old version back, and it is up" || fail "killed at up ($rc): $(tail -2 "$LOG"); $(grep VERSION "$ROOT/tonatiuh.env"); $s"
# T9: a cut between writing update-finish and removing update-state (an update from 0.3 that had already switched) never puts the
# 0.3 copy back over the live root
copy=$ROOT.0.0.9-backup-test; mkdir -p "$copy"; echo 0.3 >"$copy/mark"; echo "$copy" >"$ROOT/.update-03"
printf 'backup=%s\nold=0.0.9\nnew=0.1.0\n' "$copy" >"$ROOT.update-state"; printf 'backup=%s\nold=0.0.9\n' "$copy" >"$ROOT.update-finish"
s=$(sh "$ROOT/tonatiuh" update "$tmp/new" --yes 2>&1 </dev/null); rc=$?
[ -f "$ROOT/install.json" ] && [ ! -e "$ROOT/mark" ] && [ -f "$copy/mark" ] && [ ! -e "$ROOT.update-state" ] && [ ! -e "$ROOT/.update-03" ] &&
  ok "update-state and update-finish both there: the 0.3 copy is not restored, the state is dropped" || fail "state+finish ($rc): $(ls "$ROOT" | head -5); $s"
[ "$rc" = 0 ] && grep -q 'TONATIUH_VERSION=0.1.1' "$ROOT/tonatiuh.env" && ok "and the update goes on" || fail "state+finish, no update ($rc): $s"
# verification 0.5 VT9 (audit 0.5 T9): a kill once the new version is up (here, as its firewall limit is applied) is no longer a
# rollback: the new version stays, nothing is stopped or put back, and it does not claim to have gone back
setup debian-13; with_docker; tonatiuh install --yes --firewall no --limit yes >"$tmp/s" 2>&1 || fail "install --limit yes: $(tail -2 "$tmp/s")"
fake iptables '[ "$1 $2 $3" != "-t raw -N" ] || [ ! -f "$STATE/limit-term" ] || { rm -f "$STATE/limit-term"; kill -TERM "$PPID"; }; [ "$1" != -C ] || exit 1; exit 0'
touch "$STATE/limit-term"; : >"$LOG"
s=$(LANG=C.UTF-8 sh "$ROOT/tonatiuh" update "$tmp/new" --yes 2>&1 </dev/null); rc=$?
[ ! -e "$STATE/limit-term" ] && grep -q 'TONATIUH_VERSION=0.1.1' "$ROOT/tonatiuh.env" && ! grep -q 'went back' <<<"$s" &&
  [ -z "$(sed -n '/ up -d --wait/,$p' "$LOG" | grep -E 'compose .* (down|stop)')" ] &&
  ok "killed after the new version is up: it stays up, nothing rolled back" || fail "killed after up ($rc): $(tail -3 "$LOG"); $s"
finish "update within 0.4"
