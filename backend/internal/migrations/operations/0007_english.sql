-- 0.4: everything in English. Tables and columns get their English names; tables whose CHECK lists change are rebuilt with their values
-- translated. The audit log (asientos) is only renamed: its rows are hash-chained and are never rewritten. JSON kept in columns, settings
-- keys and the remaining stored values are rewritten by the Go step that runs right after this file, in the same transaction.
PRAGMA defer_foreign_keys = ON;

CREATE TABLE users (
  id TEXT PRIMARY KEY, user TEXT NOT NULL UNIQUE COLLATE NOCASE, name TEXT NOT NULL, role TEXT NOT NULL CHECK (role IN ('admin','viewer')),
  active INTEGER NOT NULL, key TEXT NOT NULL, last_login INTEGER, preferences TEXT NOT NULL DEFAULT '', created INTEGER NOT NULL
) STRICT;
INSERT INTO users SELECT id, usuario, nombre, CASE rol WHEN 'lector' THEN 'viewer' ELSE rol END, activo, clave, ultima_entrada, preferencias, creado FROM usuarios;

CREATE TABLE wall_keys (
  id TEXT PRIMARY KEY, name TEXT NOT NULL, fingerprint BLOB NOT NULL UNIQUE, preferences TEXT NOT NULL DEFAULT '',
  created INTEGER NOT NULL, last INTEGER, revoked INTEGER
) STRICT;
INSERT INTO wall_keys SELECT id, nombre, huella, preferencias, creada, ultima, revocada FROM llaves_pared;

CREATE TABLE sessions (
  id TEXT PRIMARY KEY, fingerprint BLOB NOT NULL UNIQUE, user TEXT REFERENCES users (id) ON DELETE CASCADE,
  key TEXT REFERENCES wall_keys (id) ON DELETE CASCADE, since TEXT NOT NULL, device TEXT NOT NULL, start INTEGER NOT NULL, last INTEGER NOT NULL,
  CHECK ((user IS NULL) <> (key IS NULL))
) STRICT;
INSERT INTO sessions SELECT id, huella, usuario, llave, desde, aparato, inicio, ultima FROM sesiones;

CREATE TABLE user_devices (user TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE, since TEXT NOT NULL, last INTEGER NOT NULL, PRIMARY KEY (user, since)) STRICT, WITHOUT ROWID;
INSERT INTO user_devices SELECT usuario, desde, ultima FROM aparatos;

CREATE TABLE devices (
  id TEXT PRIMARY KEY, name TEXT NOT NULL, type TEXT NOT NULL, icon TEXT NOT NULL, model TEXT NOT NULL, owner TEXT NOT NULL, notes TEXT NOT NULL,
  stage TEXT NOT NULL CHECK (stage IN ('new','approved','in_use','retired')), location TEXT, monitoring TEXT NOT NULL, network_role TEXT NOT NULL,
  streams TEXT NOT NULL, replaces TEXT, previous_stage TEXT, revision INTEGER NOT NULL
) STRICT;
INSERT INTO devices SELECT id, nombre, tipo, icono, modelo, dueno, notas,
  CASE etapa WHEN 'nuevo' THEN 'new' WHEN 'aprobado' THEN 'approved' WHEN 'en_uso' THEN 'in_use' WHEN 'retirado' THEN 'retired' ELSE etapa END,
  lugar, vigilancia, rol_red, flujos, reemplaza_a,
  CASE etapa_previa WHEN 'nuevo' THEN 'new' WHEN 'aprobado' THEN 'approved' WHEN 'en_uso' THEN 'in_use' WHEN 'retirado' THEN 'retired' ELSE etapa_previa END,
  revision FROM equipos;

CREATE TABLE interfaces_new (
  id TEXT PRIMARY KEY, device TEXT NOT NULL REFERENCES devices (id) ON DELETE CASCADE, mac TEXT,
  ip_mode TEXT NOT NULL CHECK (ip_mode IN ('fixed','reservation','dhcp','none')), expected_ip TEXT, position INTEGER NOT NULL
) STRICT;
INSERT INTO interfaces_new SELECT id, equipo, mac,
  CASE modo_ip WHEN 'fija' THEN 'fixed' WHEN 'reserva' THEN 'reservation' WHEN 'ninguna' THEN 'none' ELSE modo_ip END, ip_esperada, orden FROM interfaces;

CREATE TABLE links (
  id TEXT PRIMARY KEY, a TEXT NOT NULL REFERENCES devices (id) ON DELETE CASCADE, a_port TEXT, b TEXT NOT NULL REFERENCES devices (id) ON DELETE CASCADE, b_port TEXT,
  type TEXT NOT NULL CHECK (type IN ('cable','wifi','logical')), origin TEXT NOT NULL CHECK (origin IN ('manual','discovered'))
) STRICT;
INSERT INTO links SELECT id, a, a_puerto, b, b_puerto, CASE tipo WHEN 'logico' THEN 'logical' ELSE tipo END,
  CASE origen WHEN 'descubierto' THEN 'discovered' ELSE origen END FROM enlaces;

CREATE TABLE revisions (
  n INTEGER PRIMARY KEY AUTOINCREMENT, id TEXT NOT NULL UNIQUE, group_id TEXT NOT NULL, at INTEGER NOT NULL, who TEXT NOT NULL,
  object TEXT NOT NULL CHECK (object IN ('device','link','diagram')), object_id TEXT NOT NULL, summary TEXT NOT NULL, before TEXT, after TEXT,
  undone INTEGER NOT NULL DEFAULT 0, undoes TEXT
) STRICT;
INSERT INTO revisions SELECT n, id, grupo, cuando, quien, CASE objeto WHEN 'equipo' THEN 'device' WHEN 'enlace' THEN 'link' WHEN 'diagrama' THEN 'diagram' ELSE objeto END,
  objeto_id, resumen, antes, despues, deshecha, deshace FROM revisiones;

CREATE TABLE pruned_revisions (object TEXT NOT NULL, object_id TEXT NOT NULL, n INTEGER NOT NULL, PRIMARY KEY (object, object_id)) STRICT;
INSERT INTO pruned_revisions SELECT CASE objeto WHEN 'equipo' THEN 'device' WHEN 'enlace' THEN 'link' WHEN 'diagrama' THEN 'diagram' ELSE objeto END, objeto_id, n
  FROM revisiones_podadas;

CREATE TABLE backups (
  device TEXT NOT NULL, id TEXT NOT NULL, file TEXT NOT NULL, type TEXT NOT NULL CHECK (type IN ('text','json','binary')), bytes INTEGER NOT NULL,
  taken INTEGER NOT NULL, origin TEXT NOT NULL CHECK (origin IN ('button','weekly','uploaded')), sum TEXT NOT NULL, PRIMARY KEY (device, id)
) STRICT, WITHOUT ROWID;
INSERT INTO backups SELECT equipo, id, archivo, CASE tipo WHEN 'texto' THEN 'text' WHEN 'binario' THEN 'binary' ELSE tipo END, bytes, tomado,
  CASE origen WHEN 'boton' THEN 'button' WHEN 'semanal' THEN 'weekly' WHEN 'subido' THEN 'uploaded' ELSE origen END, suma FROM respaldos;

CREATE TABLE actions (
  n INTEGER PRIMARY KEY AUTOINCREMENT, id TEXT NOT NULL UNIQUE, action TEXT NOT NULL, port TEXT,
  phase TEXT NOT NULL CHECK (phase IN ('in_progress','done','failed')), before TEXT, after TEXT, detail TEXT NOT NULL, start INTEGER NOT NULL, end INTEGER,
  who TEXT NOT NULL, since TEXT NOT NULL
) STRICT;
INSERT INTO actions SELECT n, id, accion, puerto, CASE fase WHEN 'en_curso' THEN 'in_progress' WHEN 'hecha' THEN 'done' WHEN 'fallo' THEN 'failed' ELSE fase END,
  antes, despues, detalle, inicio, fin, quien, desde FROM acciones;

DROP TABLE sesiones;
DROP TABLE aparatos;
DROP TABLE usuarios;
DROP TABLE llaves_pared;
DROP TABLE interfaces;
DROP TABLE enlaces;
DROP TABLE equipos;
DROP TABLE revisiones;
DROP TABLE revisiones_podadas;
DROP TABLE respaldos;
DROP TABLE acciones;
ALTER TABLE interfaces_new RENAME TO interfaces;
DELETE FROM sqlite_sequence WHERE name IN ('revisiones', 'acciones');

-- renamed only
ALTER TABLE ajustes RENAME TO settings;
ALTER TABLE settings RENAME COLUMN clave TO key;
ALTER TABLE settings RENAME COLUMN valor TO value;
ALTER TABLE diagramas RENAME TO diagrams;
ALTER TABLE diagrams RENAME COLUMN titulo TO title;
ALTER TABLE diagrams RENAME COLUMN nodos TO nodes;
ALTER TABLE diagrams RENAME COLUMN grupos TO groups;
ALTER TABLE pisos RENAME TO floors;
ALTER TABLE floors RENAME COLUMN orden TO position;
ALTER TABLE floors RENAME COLUMN titulo TO title;
ALTER TABLE floors RENAME COLUMN altura_cm TO height_cm;
ALTER TABLE floors RENAME COLUMN muros TO wall_segments;
ALTER TABLE floors RENAME COLUMN cuartos TO rooms;
ALTER TABLE floors RENAME COLUMN dibujo TO drawing;
ALTER TABLE floors RENAME COLUMN ancho_cm TO width_cm;
ALTER TABLE floors RENAME COLUMN fondo_cm TO depth_cm;
ALTER TABLE floors RENAME COLUMN fondo TO background;
ALTER TABLE respaldo_intentos RENAME TO backup_attempts;
ALTER TABLE backup_attempts RENAME COLUMN equipo TO device;
ALTER TABLE backup_attempts RENAME COLUMN cuando TO at;

-- the audit log: names only, never its rows
DROP TRIGGER asientos_no_cambia;
DROP TRIGGER asientos_no_borra;
ALTER TABLE asientos RENAME TO audit_entries;
ALTER TABLE audit_entries RENAME COLUMN cuando TO at;
ALTER TABLE audit_entries RENAME COLUMN quien TO who;
ALTER TABLE audit_entries RENAME COLUMN desde TO since;
ALTER TABLE audit_entries RENAME COLUMN que TO what;
ALTER TABLE audit_entries RENAME COLUMN objeto TO object;
ALTER TABLE audit_entries RENAME COLUMN antes TO before;
ALTER TABLE audit_entries RENAME COLUMN despues TO after;
ALTER TABLE audit_entries RENAME COLUMN detalle TO detail;
CREATE TRIGGER audit_entries_no_update BEFORE UPDATE ON audit_entries BEGIN SELECT RAISE(ABORT, 'the audit log is not edited'); END;
CREATE TRIGGER audit_entries_no_delete BEFORE DELETE ON audit_entries BEGIN SELECT RAISE(ABORT, 'the audit log is not deleted'); END;

CREATE INDEX sessions_last_login ON sessions (last);
CREATE INDEX interfaces_device ON interfaces (device);
CREATE INDEX interfaces_mac ON interfaces (mac);
CREATE INDEX revisions_object ON revisions (object, object_id, n);
CREATE INDEX revisions_group ON revisions (group_id);
