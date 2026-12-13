#!/bin/bash
# Audit 0.5 T1: «tonatiuh install» over a finished installation refuses and changes nothing: it is «update» that moves a version
# forward with its data. A cut install (no «done» record) still runs again.
source "$(dirname "$0")/common.sh"
echo "install over an installation"
setup debian-13; with_docker
tonatiuh install --yes --firewall no >"$tmp/s" 2>&1 || { fail "install failed"; cat "$tmp/s"; }
echo '{"edited": "by hand"}' >"$ROOT/config/core.json"; sum=$(cd "$ROOT" && find . -type f -exec sha256sum {} + | sort | sha256sum)
s=$(LANG=C.UTF-8 tonatiuh install --yes --firewall no --https-port 8443 2>&1); rc=$?
[ "$rc" != 0 ] && grep -q "Tonatiuh is already installed in $ROOT" <<<"$s" && grep -q 'tonatiuh update' <<<"$s" &&
  ok "over a finished installation: refuses, and says to update" || fail "install over an install ($rc): $(tail -3 <<<"$s")"
[ "$(cd "$ROOT" && find . -type f -exec sha256sum {} + | sort | sha256sum)" = "$sum" ] && ok "and changes nothing (an edited core.json stays)" || fail "the refused install changed the root"
s=$(LANG=es_MX.UTF-8 tonatiuh install --yes --firewall no 2>&1); grep -q "Tonatiuh ya está instalado en $ROOT" <<<"$s" && ok "and in Spanish" || fail "es: $(tail -2 <<<"$s")"
# a 0.3 root (its manifest is instalacion.json): the same
setup debian-13; with_docker; mkdir -p "$ROOT"; echo '[{"tipo": "hecho", "valor": "completo"}]' >"$ROOT/instalacion.json"
s=$(LANG=C.UTF-8 tonatiuh install --yes --firewall no 2>&1); rc=$?
[ "$rc" != 0 ] && grep -q "already installed" <<<"$s" && ok "over a 0.3 installation (instalacion.json): refuses too" || fail "over 0.3 ($rc): $(tail -2 <<<"$s")"
# a cut install has no «done» record: it carries on
setup debian-13; with_docker
tonatiuh install --yes --firewall no >"$tmp/s" 2>&1
grep -v '"type": "done"' "$ROOT/install.json" >"$tmp/m" && cp "$tmp/m" "$ROOT/install.json"
s=$(tonatiuh install --yes --firewall no 2>&1); rc=$?
[ "$rc" = 0 ] && ok "a cut install (no «done» record) still runs again" || fail "cut install ($rc): $(tail -3 <<<"$s")"
finish "install over an installation"
