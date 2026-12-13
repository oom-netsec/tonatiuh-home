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
finish "update within 0.4"
