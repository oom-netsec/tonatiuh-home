#!/bin/bash
# tonatiuh update from 0.3.x (design §A.4): a full copy first, then the CLI's own renames, then «core -upgrade /host» (Backend:
# the data, settings, secrets, store and configuration), then start and check; on any failure, back to 0.3 with its data. The
# 0.3 side is the real 0.3.1 CLI (3b035d8), installed and then asked to update, as a user would.
GIT=$(command -v git)   # before the harness narrows PATH to its fakes
source "$(dirname "$0")/common.sh"
echo "update from 0.3"
P03=$tmp/p03
# the 0.3.1 package: its CLI, compose and site templates from git, images named as 0.3 named them
paquete03() {
  rm -rf "$P03"; mkdir -p "$P03/config"
  for f in tonatiuh instalar.sh compose/compose.yml compose/compose.tftp.yml; do "$GIT" -C "$REPO" show "3b035d8:release/$f" >"$P03/${f##*/}"; done
  for s in nucleo recolector ejecutor descubridor; do "$GIT" -C "$REPO" show "3b035d8:release/sitio/$s.json" >"$P03/config/$s.json"; done
  printf 'version=0.3.1\ncommit=0\narquitecturas=amd64 arm64\n' >"$P03/version.txt"
  for a in amd64 arm64; do
    echo "imagen $a" | gzip >"$tmp/imagenes-$a.tar.gz"
    for s in puerta nucleo recolector ejecutor go2rtc mosquitto descubridor; do echo "tonatiuh-producto/$s:0.3.1 0"; done >"$P03/imagenes-$a.txt"
  done
  tar -C "$tmp" -cf "$P03/tonatiuh-imagenes-0.3.1.tar" imagenes-amd64.tar.gz imagenes-arm64.tar.gz
}
# the 0.4 package: the harness's, as 0.4.0
paquete04() { sed -i 's/^version=.*/version=0.4.0/' "$PAQ/version.txt"; sed -i 's/:0.1.0 /:0.4.0 /' "$PAQ"/imagenes-*.txt
  mv "$PAQ/tonatiuh-imagenes-0.1.0.tar" "$PAQ/tonatiuh-imagenes-0.4.0.tar"; }
# what a fake «core -upgrade» does: the renames Backend's does (enough of them for the CLI's steps), or it fails
upgrade_ok() { cat >"$ESTADO/upgrade.sh" <<'EOF'
#!/bin/bash
r=$1; cd "$r" || exit 1
for x in datos:data ajustes:settings almacen:store secretos:secrets ancla:anchor copias:archives agentes:agents ejecutor:executor puerta:edge; do
  [ ! -e "${x%%:*}" ] || mv "${x%%:*}" "${x#*:}"; done
for x in nucleo:core recolector:collector ejecutor:executor descubridor:discovery; do
  [ ! -e "config/${x%%:*}.json" ] || mv "config/${x%%:*}.json" "config/${x#*:}.json"
  [ ! -e "secrets/${x%%:*}" ] || mv "secrets/${x%%:*}" "secrets/${x#*:}"; done
[ ! -e data/primer-arranque.txt ] || mv data/primer-arranque.txt data/first-run.txt
sed -i 's/"escucha"/"listen"/' config/core.json
echo upgraded >>"$r/.upgraded"
EOF
  chmod +x "$ESTADO/upgrade.sh"; }
upgrade_falla() { printf '#!/bin/sh\necho "upgrade: settings/connectors.json: unknown connector «x»" >&2\nexit 1\n' >"$ESTADO/upgrade.sh"; chmod +x "$ESTADO/upgrade.sh"; }
instalar03() {
  preparar debian-13; con_docker; paquete03
  sh "$P03/tonatiuh" instalar --si --cortafuegos no >"$tmp/s03" 2>&1 || { mal "0.3.1 did not install: $(tail -3 "$tmp/s03")"; return 1; }
  echo QWERTY23 >"$RAIZ/datos/primer-arranque.txt"; echo "datos de la casa" >"$RAIZ/datos/operacion.db"
  paquete04
}
foto_raiz() { (cd "$RAIZ" && find . -printf '%p %y %m\n' | sort && find . -type f -exec sha256sum {} + | sort); }

# 1. a good update
instalar03 || exit 1
[ -f "$RAIZ/instalacion.json" ] && grep -q '^PUERTO_HTTPS=443$' "$RAIZ/tonatiuh.env" && bien "a 0.3.1 install to update" || mal "0.3.1 layout: $(ls "$RAIZ")"
upgrade_ok; : >"$LOG"
s=$(sh "$RAIZ/tonatiuh" actualizar "$PAQ" --si 2>&1 </dev/null); rc=$?
[ "$rc" = 0 ] && bien "the 0.3 CLI's «actualizar» hands over to 0.4's «update», which finishes" || mal "update failed ($rc): $s"
grep -q "upgraded" "$RAIZ/.upgraded" 2>/dev/null && grep -qE "docker run --rm --network none --user 0 .*-v $RAIZ:/host:z .*tonatiuh-product/core:0.4.0 -upgrade /host" "$LOG" &&
  bien "core -upgrade /host ran from the 0.4 core image, without network" || mal "core -upgrade: $(grep -- '-upgrade' "$LOG")"
n=$(grep -nE "compose .*(down|stop)" "$LOG" | head -1 | cut -d: -f1); u=$(grep -n -- '-upgrade /host' "$LOG" | head -1 | cut -d: -f1)
[ -n "$n" ] && [ -n "$u" ] && [ "$n" -lt "$u" ] && bien "0.3 is stopped before anything is migrated" || mal "order: stop $n, upgrade $u"
b=$(ls -d "$RAIZ".0.3.1-backup-*/ 2>/dev/null | head -1); b=${b%/}
[ -n "$b" ] && [ -f "$b/instalacion.json" ] && [ "$(cat "$b/datos/operacion.db")" = "datos de la casa" ] && bien "a full copy of the 0.3 tree is kept next to it" || mal "backup: ${b:-none}"
grep -q "$b" <<<"$s" && bien "and the message says where it is" || mal "message: $s"
[ -f "$RAIZ/install.json" ] && [ ! -e "$RAIZ/instalacion.json" ] && grep -q '^{"version": "0.4.0", "items": \[$' "$RAIZ/install.json" &&
  grep -q "{\"type\": \"dir\", \"value\": \"$RAIZ/data\"}" "$RAIZ/install.json" && grep -q "{\"type\": \"file\", \"value\": \"$RAIZ/secrets/core/collector-key\"}" "$RAIZ/install.json" &&
  ! grep -qE '"(tipo|valor)"|/datos"|/secretos/|tonatiuh-producto/' "$RAIZ/install.json" && grep -q '"value": "tonatiuh-product/core:0.4.0"' "$RAIZ/install.json" &&
  bien "the manifest becomes install.json: keys, types, renamed paths, the new images and not the old" || mal "install.json: $(head -12 "$RAIZ/install.json")"
for v in HTTPS_PORT=443 TONATIUH_VERSION=0.4.0 TONATIUH_ROOT=$RAIZ NETWORK_BASE= LAN_NETWORK= TONATIUH_ENGINE=docker LIMIT=; do
  grep -q "^$v" "$RAIZ/tonatiuh.env" || mal "tonatiuh.env lacks $v"; done
grep -qE '^(PUERTO_|RED_|NOMBRE|DOS_PUNTOS|LIMITAR|TONATIUH_RAIZ|TONATIUH_MOTOR)' "$RAIZ/tonatiuh.env" && mal "0.3 keys left: $(cat "$RAIZ/tonatiuh.env")" || bien "tonatiuh.env: rewritten with the English keys, same values"
[ -f "$RAIZ/config/baked.env" ] && grep -q '^LAN_NETWORK=' "$RAIZ/config/baked.env" && [ ! -e "$RAIZ/config/horneado.env" ] && bien "horneado.env → baked.env" || mal "baked.env"
[ -d "$RAIZ/backups" ] && [ ! -e "$RAIZ/respaldos" ] && bien "respaldos/ → backups/" || mal "backups/"
grep -q '"192.0.2.10"' "$RAIZ/config/core.json" && grep -q '"listen": "0.0.0.0:8080"' "$RAIZ/config/core.json" && [ -f "$RAIZ/config/core.json.installed" ] &&
  [ ! -e "$RAIZ/config/core.json.new" ] && bien "an unedited configuration takes the 0.4 template, with this machine's values" || mal "core.json: $(ls "$RAIZ/config")"
grep -q '^  core:$' "$RAIZ/compose/compose.yml" && grep -q 'TONATIUH_ROOT=' "$SIS/usr/local/bin/tonatiuh" && grep -q 'tonatiuh limit$' "$SIS/etc/systemd/system/tonatiuh.service" &&
  bien "the 0.4 compose file, CLI and unit" || mal "compose/CLI/unit"
grep -q '^docker rmi tonatiuh-producto/nucleo:0.3.1$' "$LOG" && bien "the 0.3 images go once 0.4 is up" || mal "old images: $(grep rmi "$LOG")"
grep -q 'label=proyecto=tonatiuh-producto' "$LOG" && bien "and what is left with the 0.3 label (networks, volumes)" || mal "old label"
s=$(env LANG=C sh "$RAIZ/tonatiuh" status 2>&1); grep -q "Tonatiuh 0.4.0 in" <<<"$s" && bien "status: 0.4.0" || mal "status: $s"
grep -q 'One-time code' <<<"$s" && grep -q 'QWERTY23' <<<"$s" && bien "the one-time code still shows (data/first-run.txt)" || mal "code: $s"

# 2. core -upgrade fails: back to 0.3, with its data, exactly as it was
instalar03 || exit 1
antes=$(foto_raiz); upgrade_falla; : >"$LOG"
s=$(sh "$RAIZ/tonatiuh" actualizar "$PAQ" --si 2>&1 </dev/null); rc=$?
[ "$rc" != 0 ] && grep -q "connectors.json: unknown connector" <<<"$s" && bien "a failed core -upgrade stops the update and says why" || mal "failed upgrade ($rc): $s"
[ "$(foto_raiz)" = "$antes" ] && bien "the 0.3 tree is back exactly as it was (data, configuration, manifest)" || mal "tree changed: $(diff <(echo "$antes") <(foto_raiz) | head -8)"
grep -q 'TONATIUH_VERSION=0.3.1' "$RAIZ/tonatiuh.env" && [ "$(tail -1 "$LOG" | grep -c ' up ')" = 1 ] && bien "and 0.3.1 is started again" || mal "0.3 not restarted: $(tail -2 "$LOG")"
f=$(ls -d "$RAIZ".0.4.0-failed-*/ 2>/dev/null | head -1); f=${f%/}; [ -n "$f" ] && grep -q "$f" <<<"$s" && bien "the half-migrated tree is kept aside and named" || mal "failed tree: ${f:-none}"
! grep -q '^docker rmi tonatiuh-producto' "$LOG" && bien "the 0.3 images stay" || mal "0.3 images removed"

# 3. 0.4 does not start healthy: back to 0.3 too
instalar03 || exit 1
antes=$(foto_raiz); upgrade_ok; touch "$ESTADO/up-fails"; : >"$LOG"
s=$(sh "$RAIZ/tonatiuh" actualizar "$PAQ" --si 2>&1 </dev/null); rc=$?
[ "$rc" != 0 ] && [ "$(foto_raiz)" = "$antes" ] && grep -q 'TONATIUH_VERSION=0.3.1' "$RAIZ/tonatiuh.env" && bien "0.4 unhealthy: back to 0.3 with its data" || mal "unhealthy ($rc): $s"
grep -q 'instalar --si\|install --yes' "$SIS/etc/systemd/system/tonatiuh.service" && mal "unit" || { grep -q 'tonatiuh limitar$' "$SIS/etc/systemd/system/tonatiuh.service" && bien "and the 0.3 unit is back" || mal "unit: $(grep Exec "$SIS/etc/systemd/system/tonatiuh.service")"; }

# 4. not enough disk for the copy: nothing is touched
instalar03 || exit 1
antes=$(foto_raiz); upgrade_ok; : >"$LOG"
s=$(TONATIUH_TEST_FREE_KB=1 sh "$RAIZ/tonatiuh" actualizar "$PAQ" --si 2>&1 </dev/null); rc=$?
[ "$rc" != 0 ] && grep -qiE "disk|disco" <<<"$s" && [ "$(foto_raiz)" = "$antes" ] && [ -z "$(mutantes)" ] && bien "without room for the copy it stops before touching anything" || mal "disk ($rc): $s"
fin "update from 0.3"
