#!/bin/bash
# tonatiuh update from 0.3.1 with the REAL «core -upgrade» (audit 0.4, M9): the core built from this tree migrates a 0.3.1 root that
# holds real 0.3.1 data (its databases made from 0.3.1's own migrations, its files in 0.3.1's shapes), through the real 0.3.1 CLI's
# «actualizar». Then every piece of household data must be there under 0.4's names (M1, M2, M4-M7), and a failed upgrade must give
# the 0.3 tree back byte for byte. update_03_test.sh checks the CLI's steps with a fake upgrade; this one checks the data.
GIT=$(command -v git) PY=$(command -v python3) GO=$(command -v go)   # before the harness narrows PATH to its fakes
source "$(dirname "$0")/common.sh"
echo "update from 0.3, real core -upgrade"
# a missing tool is red, never a skip (verification 0.5, guard hygiene: as in all.sh, a check that cannot run is not a green)
[ -d "$REPO/backend" ] && [ -n "$GO" ] && [ -n "$PY" ] || { fail "needs backend/, go and python3"; finish "update from 0.3, real"; exit; }
(source "$REPO/release/env.sh" && cd "$REPO/backend" && CGO_ENABLED=0 "$GO" build -o "$tmp/core" ./cmd/core) || { fail "the core does not build"; finish "update from 0.3, real"; exit; }
O=635e95c   # 0.3.1
P03=$tmp/p03 MIG=$tmp/mig03
for d in operacion series; do
  mkdir -p "$MIG/$d"
  for f in $("$GIT" -C "$REPO" ls-tree --name-only "$O" "backend/internal/migraciones/$d/"); do "$GIT" -C "$REPO" show "$O:$f" >"$MIG/$d/${f##*/}"; done
done
# the 0.3.1 package and the 0.4 one, as update_03_test.sh makes them
package_03() {
  rm -rf "$P03"; mkdir -p "$P03/config"
  for f in tonatiuh instalar.sh compose/compose.yml compose/compose.tftp.yml; do "$GIT" -C "$REPO" show "$O:release/$f" >"$P03/${f##*/}"; done
  for s in nucleo recolector ejecutor descubridor; do "$GIT" -C "$REPO" show "$O:release/sitio/$s.json" >"$P03/config/$s.json"; done
  printf 'version=0.3.1\ncommit=0\narquitecturas=amd64 arm64\n' >"$P03/version.txt"
  for a in amd64 arm64; do
    echo "image $a" | gzip >"$tmp/imagenes-$a.tar.gz"
    for s in puerta nucleo recolector ejecutor go2rtc mosquitto descubridor; do echo "tonatiuh-producto/$s:0.3.1 0"; done >"$P03/imagenes-$a.txt"
  done
  tar -C "$tmp" -cf "$P03/tonatiuh-imagenes-0.3.1.tar" imagenes-amd64.tar.gz imagenes-arm64.tar.gz
}
package_04() { sed -i 's/^version=.*/version=0.4.0/' "$PKG/version.txt"; sed -i 's/:0.1.0 /:0.4.0 /' "$PKG"/images-*.txt
  mv "$PKG/tonatiuh-images-0.1.0.tar" "$PKG/tonatiuh-images-0.4.0.tar"; resum "$PKG"; }
py() { "$PY" -I -c "$@"; }
# q <db> <sql>: the rows, tab-separated
q() { py 'import sqlite3,sys
for r in sqlite3.connect(sys.argv[1]).execute(sys.argv[2]): print("\t".join("" if v is None else str(v) for v in r))' "$@"; }
# counts <db>: «table rows» for every table, by its 0.4 name (the migrations table and sqlite_sequence aside)
counts() { py 'import sqlite3,sys
en={"usuarios":"users","llaves_pared":"wall_keys","sesiones":"sessions","aparatos":"user_devices","equipos":"devices","enlaces":"links",
 "revisiones":"revisions","revisiones_podadas":"pruned_revisions","respaldos":"backups","acciones":"actions","ajustes":"settings","diagramas":"diagrams",
 "pisos":"floors","respaldo_intentos":"backup_attempts","asientos":"audit_entries","muestras":"samples","eventos":"events","vistos":"seen",
 "presentes":"present","puertos_muestras":"port_samples","puertos_estado":"port_state","mac_puerto":"mac_port","muestras_cable":"cable_samples",
 "metricas":"metrics","metricas_hora":"hourly_metrics","estados":"states","caidas_internet":"internet_outages","importaciones":"imports"}
c=sqlite3.connect(sys.argv[1])
for (t,) in c.execute("SELECT name FROM sqlite_master WHERE type=\"table\" AND name NOT IN (\"migraciones\",\"migrations\",\"sqlite_sequence\") ORDER BY name"):
  print(en.get(t,t), c.execute("SELECT COUNT(*) FROM \"%s\"" % t).fetchone()[0])' "$1" | sort; }

# Example data only (192.0.2.x, 00:00:5E:00:53:xx); ids are UUIDs as 0.3.1 checks them.
ADMIN=0b5e7c1a-0000-4000-8000-000000000001 CAM=0b5e7c1a-0000-4000-8000-0000000000c1 PC=0b5e7c1a-0000-4000-8000-0000000000c2
PERM=0b5e7c1a-0000-4000-8000-0000000000a1 PERM2=0b5e7c1a-0000-4000-8000-0000000000a2 ACT=0b5e7c1a-0000-4000-8000-0000000000a3
PASS=prueba-camara-123 KEYHASH='$argon2id$v=19$m=65536,t=3,p=2$cHJ1ZWJh$cHJ1ZWJhLWRlLWhhc2g'
# real_data: 0.3.1's databases from its own migrations, with a household in them, and its files in 0.3.1's shapes
real_data() {
  rm -f "$ROOT/datos/operacion.db" "$ROOT/datos/series.db"
  py 'import sqlite3,sys,os,hashlib
root,mig=sys.argv[1],sys.argv[2]
def make(db,d):
  c=sqlite3.connect(db)
  c.execute("CREATE TABLE migraciones (n INTEGER PRIMARY KEY, nombre TEXT NOT NULL, suma TEXT NOT NULL, cuando TEXT NOT NULL)")
  for i,f in enumerate(sorted(os.listdir(os.path.join(mig,d)))):
    t=open(os.path.join(mig,d,f),"rb").read(); c.executescript(t.decode())
    c.execute("INSERT INTO migraciones VALUES (?,?,?,?)",(i+1,f,hashlib.sha256(t).hexdigest(),"2026-06-01T10:00:00Z"))
  return c
o=make(root+"/datos/operacion.db","operacion")
admin,cam,pc,keyhash=sys.argv[3:7]
o.execute("INSERT INTO usuarios VALUES (?,?,?,?,?,?,?,?,?)",(admin,"admin","Admin de prueba","admin",1,keyhash,1780000000,"{\"tema\":\"oscuro\"}",1770000000))
dev=lambda i,n,t,fl: o.execute("INSERT INTO equipos VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",(i,n,t,t,"Modelo X","Casa","","en_uso",None,
  "{\"tipo\":\"ping\",\"puerto\":null,\"calidad\":false,\"seApagaAProposito\":false}",
  "{\"emisorSyslog\":false,\"presencia\":false,\"puntoFijo\":false,\"ap\":null,\"regla\":null}",fl,None,None,1))
dev(cam,"Cámara de prueba","camara","[{\"tipo\":\"rtsp\",\"canal\":null,\"secreto\":\"puesto\",\"ruta\":\"/stream1\"}]")
dev(pc,"PC de prueba","computadora","[]")
o.execute("INSERT INTO interfaces VALUES (?,?,?,?,?,?)",(cam+"-i","%s"%cam,"00:00:5E:00:53:01","fija","192.0.2.21",0))
o.execute("INSERT INTO interfaces VALUES (?,?,?,?,?,?)",(pc+"-i",pc,"00:00:5E:00:53:02","dhcp",None,0))
o.execute("INSERT INTO enlaces VALUES (?,?,?,?,?,?,?)",("e1",cam,None,pc,"Gi0/5","cable","manual"))
nodes="[{\"equipo\":\"%s\",\"x\":10,\"y\":20,\"grupo\":\"g1\"},{\"equipo\":\"%s\",\"x\":60,\"y\":20,\"grupo\":null}]"%(cam,pc)
groups="[{\"id\":\"g1\",\"titulo\":\"Sala\",\"color\":\"#336699\",\"x\":0,\"y\":0,\"ancho\":100,\"alto\":80}]"
o.execute("INSERT INTO diagramas VALUES (?,?,?,?,?)",("principal","Red de la casa",2,nodes,groups))
o.execute("INSERT INTO revisiones (id,grupo,cuando,quien,objeto,objeto_id,resumen,antes,despues) VALUES (?,?,?,?,?,?,?,?,?)",
  ("r1","r1",1780000000,"admin","diagrama","principal","Acomodó el diagrama",None,"{\"id\":\"principal\",\"titulo\":\"Red de la casa\",\"revision\":1,\"nodos\":[],\"grupos\":[]}"))
o.execute("INSERT INTO revisiones_podadas VALUES (?,?,?)",("diagrama","principal",3))
o.execute("INSERT INTO pisos (id,orden,titulo,altura_cm,muros,cuartos) VALUES (?,?,?,?,?,?)",("p1",0,"Planta baja",250,"[]","[]"))
panel="{\"paneles\":[{\"id\":\"sala\",\"revision\":1,\"nombre\":\"Sala\",\"piezas\":[{\"id\":\"x1\",\"tipo\":\"cifra\",\"ancho\":1,\"alto\":1,\"titulo\":null,\"metrica\":\"net.bajada\"}],\"escena\":null}],\"abre\":null}"
o.execute("INSERT INTO ajustes VALUES (?,?)",("paneles "+admin,panel))
o.execute("INSERT INTO respaldos VALUES (?,?,?,?,?,?,?,?)",("otro","b1","nas.cfg","texto",12,1780000000,"subido",hashlib.sha256(b"config nas\n").hexdigest()))
o.execute("INSERT INTO respaldo_intentos VALUES (?,?,?)",("otro",1780000000,1))
o.execute("INSERT INTO acciones (id,accion,puerto,fase,antes,despues,detalle,inicio,fin,quien,desde) VALUES (?,?,?,?,?,?,?,?,?,?,?)",
  ("a1","poe_apagar","Gi0/5","hecha","encendido","apagado","",1780000000,1780000005,"admin","192.0.2.30"))
o.execute("INSERT INTO asientos VALUES (?,?,?,?,?,?,?,?,?,?,?)",(1,"2026-06-01T10:00:00Z","admin","192.0.2.30","entrar",None,None,None,1,"","00"))
o.commit()
s=make(root+"/datos/series.db","series")
for k in ("net.bajada","sw.Gi0/5.entrada"):
  s.execute("INSERT INTO metricas VALUES (?,?,?,?)",(k,1780000000,1780000060,12.5))
  s.execute("INSERT INTO metricas_hora VALUES (?,?,?,?,?,?)",(k,1779998400,10,12,14,3600))
s.execute("INSERT INTO eventos VALUES (?,?,?,?,?)",(1780000000,"mac_nueva","00:00:5E:00:53:02",None,None))
s.execute("INSERT INTO estados VALUES (?,?,?)",(cam,"en_linea",1780000000))
s.execute("INSERT INTO vistos VALUES (?,?,?,?,?)",("00:00:5E:00:53:02",1770000000,1780000000,"192.0.2.22","en la red"))
s.commit()' "$ROOT" "$MIG" "$ADMIN" "$CAM" "$PC" "$KEYHASH" || return 1
  # M2: the collector's store, one file per camera; M7: the uploaded backup's file
  mkdir -p "$ROOT/almacen" "$ROOT/datos/respaldos/otro" "$ROOT/ejecutor" "$ROOT/secretos/ejecutor"
  printf '{"usuario":"admin","contrasena":"%s"}' "$PASS" >"$ROOT/almacen/$CAM.json"; chmod 600 "$ROOT/almacen/$CAM.json"
  echo "config nas" >"$ROOT/datos/respaldos/otro/nas.cfg"
  # M4: the executor's scheduled-change permissions (the main switch's and the second one's) and the second switch's journal
  local p='"id":"%s","accion":"poe_apagar","puerto":"%s","valor":null,"cuando":{"tipo":"semanal","hora":"23:00","dias":["lunes","martes"]},"zona":"Asia/Tokyo","quien":"admin","origen":"192.0.2.30","confirmado":true,"creado":"2026-06-01T10:00:00Z","descripcion":"Cámara","ultima":"0001-01-01T00:00:00Z","enLista":false,"aviso":"","huella":"ab12","revocado":false'
  printf "[{$p}]" "$PERM" Gi0/5 >"$ROOT/ejecutor/programadas.json"
  printf "[{\"switch\":\"sotano\",$p}]" "$PERM2" Gi0/7 >"$ROOT/ejecutor/programadas-sotano.json"
  printf '{"switch":"sotano","id":"%s","accion":"poe_apagar","puerto":"Gi0/7","fase":"hecha","antes":"encendido","despues":"apagado","detalle":"","inicio":"2026-06-01T23:00:00Z","fin":"2026-06-01T23:00:04Z"}\n' "$ACT" >"$ROOT/ejecutor/acciones-sotano.jsonl"
  printf '{"id":"a0","accion":"poe_apagar","puerto":"Gi0/5","fase":"hecha","antes":"encendido","despues":"apagado","detalle":"","inicio":"2026-06-01T23:00:00Z","fin":"2026-06-01T23:00:04Z"}\n' >"$ROOT/ejecutor/acciones.jsonl"
  # M5: the Wi-Fi untouchables
  printf '[{"mac":"00:00:5E:00:53:0A","porque":"PC de prueba"}]' >"$ROOT/secretos/ejecutor/ewc_intocables.json"
}
install_03() {
  setup debian-13; with_docker; package_03
  sh "$P03/tonatiuh" instalar --si --cortafuegos no >"$tmp/s03" 2>&1 || { fail "0.3.1 did not install: $(tail -3 "$tmp/s03")"; return 1; }
  real_data || { fail "0.3.1 data could not be made"; return 1; }
  package_04
  # the fake engine's «run … core:0.4.0 -upgrade /host» runs the real core on the mounted root
  printf '#!/bin/sh\nexec "%s" -upgrade "$1"\n' "$tmp/core" >"$STATE/upgrade.sh"; chmod +x "$STATE/upgrade.sh"
}
root_snapshot() { (cd "$ROOT" && find . -printf '%p %y %m\n' | sort && find . -type f -exec sha256sum {} + | sort); }
# js <file> <python expression on j>: true if it holds
js() { py 'import json,sys; j=json.load(open(sys.argv[1])); sys.exit(0 if eval(sys.argv[2]) else 1)' "$@" 2>/dev/null; }

# 1. a good update keeps every piece of the household
install_03 || exit 1
before=$( (counts "$ROOT/datos/operacion.db"; counts "$ROOT/datos/series.db") )
s=$(sh "$ROOT/tonatiuh" actualizar "$PKG" --si 2>&1 </dev/null); rc=$?
[ "$rc" = 0 ] && grep -q 'TONATIUH_VERSION=0.4.0' "$ROOT/tonatiuh.env" && ok "the real core -upgrade takes the 0.3.1 root to 0.4" || { fail "update failed ($rc): $(tail -5 <<<"$s")"; finish "update from 0.3, real"; exit; }
OPS=$ROOT/data/operations.db SER=$ROOT/data/series.db
after=$( (counts "$OPS"; counts "$SER") )
[ "$after" = "$before" ] && ok "every table keeps its rows, under its 0.4 name" || fail "row counts: $(diff <(echo "$before") <(echo "$after") | grep '^[<>]' | tr '\n' ' ')"
[ "$(q "$OPS" "SELECT user, name, role, active, key FROM users WHERE id = '$ADMIN'")" = "$(printf 'admin\tAdmin de prueba\tadmin\t1\t%s' "$KEYHASH")" ] &&
  ok "the admin account keeps its user, role and password hash" || fail "account: $(q "$OPS" "SELECT * FROM users")"
[ "$(q "$OPS" "SELECT name, stage FROM devices WHERE id = '$CAM'")" = "$(printf 'Cámara de prueba\tin_use')" ] && ok "the devices are there, their stage in English" || fail "devices: $(q "$OPS" "SELECT id, name, stage FROM devices")"
# M1: the network diagram
[ "$(q "$OPS" "SELECT id FROM diagrams")" = main ] && ok "M1: the network diagram is under the id «main», no «principal» left" || fail "M1: diagram ids: $(q "$OPS" "SELECT id FROM diagrams" | tr '\n' ' ')"
grep -q "\"$CAM\"" <<<"$(q "$OPS" "SELECT nodes FROM diagrams")" && ok "M1: with its nodes" || fail "M1: nodes: $(q "$OPS" "SELECT nodes FROM diagrams")"
[ -z "$(q "$OPS" "SELECT object_id FROM revisions WHERE object_id = 'principal' UNION ALL SELECT object_id FROM pruned_revisions WHERE object_id = 'principal'")" ] &&
  ok "M1: and its history (revisions, pruned count) follows it to «main»" || fail "M1: revisions still on «principal»: $(q "$OPS" "SELECT object, object_id FROM revisions UNION ALL SELECT object, object_id FROM pruned_revisions" | tr '\n' ' ')"
# M2: the camera's password
js "$ROOT/store/$CAM.json" "j == {'user': 'admin', 'password': '$PASS'}" && ok "M2: the camera's store file is {user, password}, same values" || fail "M2: store/$CAM.json: $(cat "$ROOT/store/$CAM.json" 2>&1)"
# M4: the executor's scheduled changes (backend/internal/executor/permissions.go: scheduledChanges.json, scheduled-<key>.json) and its journals
E=$ROOT/executor
js "$E/scheduledChanges.json" "j[0]['id'] == '$PERM' and j[0]['action'] == 'poe_off' and j[0]['port'] == 'Gi0/5' and j[0]['when'] == {'type': 'weekly', 'hour': '23:00', 'days': ['monday', 'tuesday']} and j[0]['fingerprint'] == 'ab12' and 'accion' not in j[0]" &&
  ok "M4: executor/scheduledChanges.json holds the permission, in English" || fail "M4: executor/: $(ls "$E" | tr '\n' ' ')"
js "$E/scheduled-sotano.json" "j[0]['id'] == '$PERM2' and j[0]['switch'] == 'sotano' and j[0]['port'] == 'Gi0/7' and j[0]['action'] == 'poe_off'" &&
  ok "M4: and the second switch's, executor/scheduled-sotano.json" || fail "M4: no executor/scheduled-sotano.json in English: $(cat "$E/scheduled-sotano.json" "$E/programadas-sotano.json" 2>/dev/null)"
grep -q "\"id\":\"$ACT\"" "$E/actions-sotano.jsonl" 2>/dev/null && grep -q '"phase":"done"' "$E/actions-sotano.jsonl" && ! grep -q '"fase"' "$E/actions-sotano.jsonl" &&
  ok "M4: the second switch's journal is executor/actions-sotano.jsonl, in English" || fail "M4: journal: $(cat "$E/actions-sotano.jsonl" "$E/acciones-sotano.jsonl" 2>/dev/null)"
grep -q '"phase":"done"' "$E/actions.jsonl" 2>/dev/null && ok "(control: the main switch's journal, executor/actions.jsonl, is in English)" || fail "main journal: $(cat "$E/actions.jsonl" 2>&1)"
# M5: Wi-Fi untouchables
js "$ROOT/secrets/executor/ewc_untouchables.json" "j == [{'mac': '00:00:5E:00:53:0A', 'why': 'PC de prueba'}]" &&
  ok "M5: the untouchables are {mac, why}" || fail "M5: ewc_untouchables.json: $(cat "$ROOT/secrets/executor/ewc_untouchables.json" 2>&1)"
# M6: panel metric keys follow the metrics tables
[ "$(q "$SER" "SELECT DISTINCT key FROM metrics ORDER BY key" | tr '\n' ' ')" = "net.download sw.Gi0/5.in " ] && ok "(control: the metrics are net.download and sw.Gi0/5.in)" || fail "metrics: $(q "$SER" "SELECT DISTINCT key FROM metrics")"
v=$(q "$OPS" "SELECT value FROM settings WHERE key = 'panels $ADMIN'")
grep -q '"metric": *"net.download"' <<<"$v" && ok "M6: the panel's piece shows «net.download»" || fail "M6: panel: ${v:-no «panels $ADMIN» setting}"
# M7: the «Other device» backups
[ "$(q "$OPS" "SELECT device FROM backups UNION ALL SELECT device FROM backup_attempts" | sort -u)" = other ] && ok "M7: the backup and its attempt are on the device «other»" || fail "M7: devices: $(q "$OPS" "SELECT device FROM backups UNION ALL SELECT device FROM backup_attempts" | tr '\n' ' ')"
[ "$(cat "$ROOT/data/backups/other/nas.cfg" 2>/dev/null)" = "config nas" ] && [ ! -e "$ROOT/data/backups/otro" ] && ok "M7: its file is in data/backups/other/" || fail "M7: data/backups: $(ls "$ROOT/data/backups" | tr '\n' ' ')"

# 2. the real core -upgrade fails: back to 0.3, byte for byte. a) on the files: a connectors file it cannot read
install_03 || exit 1
echo '[]' >"$ROOT/ajustes/conectores.json"
b=$(root_snapshot); s=$(sh "$ROOT/tonatiuh" actualizar "$PKG" --si 2>&1 </dev/null); rc=$?
[ "$rc" != 0 ] && grep -q 'connectors.json' <<<"$s" && ok "a failed core -upgrade (connectors file) stops the update and says why" || fail "failed upgrade ($rc): $(tail -3 <<<"$s")"
[ "$(root_snapshot)" = "$b" ] && grep -q 'TONATIUH_VERSION=0.3.1' "$ROOT/tonatiuh.env" && ok "and the 0.3 tree is back byte for byte" || fail "tree changed: $(diff <(echo "$b") <(root_snapshot) | head -8)"
# b) on the databases: operations migrates, then series refuses (a migration whose sum changed), after every file was renamed
install_03 || exit 1
py 'import sqlite3,sys; c=sqlite3.connect(sys.argv[1]); c.execute("UPDATE migraciones SET suma = ? WHERE n = 1", ("0"*64,)); c.commit()' "$ROOT/datos/series.db"
b=$(root_snapshot); s=$(sh "$ROOT/tonatiuh" actualizar "$PKG" --si 2>&1 </dev/null); rc=$?
[ "$rc" != 0 ] && grep -q '0001_base.sql' <<<"$s" && ok "a core -upgrade that fails on a database stops the update and says why" || fail "failed database upgrade ($rc): $(tail -3 <<<"$s")"
f=$(ls -d "$ROOT".0.4.0-failed-*/ 2>/dev/null | head -1)
[ -n "$(q "${f}data/operations.db" "SELECT name FROM sqlite_master WHERE name = 'users'" 2>/dev/null)" ] && ok "(the failure came after the files were renamed and operations.db migrated)" || fail "the failure was not staged as meant: ${f:-no failed tree}"
[ "$(root_snapshot)" = "$b" ] && grep -q 'TONATIUH_VERSION=0.3.1' "$ROOT/tonatiuh.env" && ok "and the 0.3 tree, operacion.db included, is back byte for byte" || fail "tree changed: $(diff <(echo "$b") <(root_snapshot) | head -8)"

finish "update from 0.3, real core -upgrade"
