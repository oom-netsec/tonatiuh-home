#!/bin/bash
# Verification 0.5c: an update over an edited configuration file leaves the new one next to it (config/<s>.json.new), and uninstall
# removes that too: nothing of config/ stays (a root begun at 0.1/0.2 has no .installed copy, so every update writes them).
source "$(dirname "$0")/common.sh"
echo "update over an edited configuration, then uninstall"
setup debian-13; with_docker
tonatiuh install --yes --firewall no >"$tmp/s" 2>&1 || { fail "install failed"; cat "$tmp/s"; }
echo ' ' >>"$ROOT/config/executor.json"   # edited
rm -f "$ROOT/config/core.json.installed"   # no reference copy, as on a root begun at 0.1/0.2: nobody can tell whether it was edited
cp -r "$PKG" "$tmp/new"; sed -i 's/^version=.*/version=0.1.1/' "$tmp/new/version.txt"; sed -i 's/:0.1.0 /:0.1.1 /' "$tmp/new"/images-*.txt
mv "$tmp/new/tonatiuh-images-0.1.0.tar" "$tmp/new/tonatiuh-images-0.1.1.tar"
sed -i 's/^{/{"new_in_0_1_1": true,/' "$tmp/new/config/core.json"; resum "$tmp/new"   # 0.1.1's core template differs
s=$(LANG=C.UTF-8 sh "$ROOT/tonatiuh" update "$tmp/new" --yes 2>&1 </dev/null) || fail "update failed: $s"
grep -q 'config/executor.json has your changes and stays' <<<"$s" && ok "an edited file: it says so" || fail "edited: $s"
grep -q 'config/core.json: kept your current file; the new default is in config/core.json.new' <<<"$s" && ! grep -q 'config/core.json has your changes' <<<"$s" &&
  ok "a file with no reference copy: kept, without claiming it was edited" || fail "no reference copy: $s"

[ -f "$ROOT/config/executor.json.new" ] && ok "the update leaves the new configuration next to the kept one" || fail "no .new: $(ls "$ROOT/config")"
grep -q "\"value\": \"$ROOT/config/executor.json.new\"" "$ROOT/install.json" &&
  ok "and records it in the manifest" || fail "the .new files are not in the manifest"
# a second update over the same .new files (written by an update before this fix, unrecorded) records them as well
grep -v '\.json\.new"' "$ROOT/install.json" >"$tmp/m" && cp "$tmp/m" "$ROOT/install.json"
cp -r "$tmp/new" "$tmp/new2"; sed -i 's/^version=.*/version=0.1.2/' "$tmp/new2/version.txt"; sed -i 's/:0.1.1 /:0.1.2 /' "$tmp/new2"/images-*.txt
mv "$tmp/new2/tonatiuh-images-0.1.1.tar" "$tmp/new2/tonatiuh-images-0.1.2.tar"; resum "$tmp/new2"
s=$(LANG=es_MX.UTF-8 sh "$ROOT/tonatiuh" update "$tmp/new2" --yes 2>&1 </dev/null) || fail "second update failed: $s"
grep -q 'config/core.json: se quedó tu archivo actual; la configuración nueva de fábrica está en config/core.json.new' <<<"$s" && ! grep -q 'config/core.json tiene cambios tuyos' <<<"$s" &&
  ok "and in Spanish" || fail "no reference copy, in Spanish: $s"
grep -q "\"value\": \"$ROOT/config/executor.json.new\"" "$ROOT/install.json" && ok "an unrecorded .new from an older update is recorded by the next one" || fail "older .new not recorded"
tonatiuh uninstall --yes >"$tmp/s" 2>&1 || { fail "uninstall failed"; cat "$tmp/s"; }
[ ! -e "$ROOT/config" ] && ok "uninstall leaves nothing of config/" || fail "left in config/: $(ls -A "$ROOT/config")"
finish "update over an edited configuration"
