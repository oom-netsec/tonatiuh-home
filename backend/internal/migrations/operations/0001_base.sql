-- Usuarios, sesiones, llaves de pared y bitácora encadenada.
CREATE TABLE usuarios (
  id TEXT PRIMARY KEY, usuario TEXT NOT NULL UNIQUE COLLATE NOCASE, nombre TEXT NOT NULL, rol TEXT NOT NULL CHECK (rol IN ('admin','lector')),
  activo INTEGER NOT NULL, clave TEXT NOT NULL, ultima_entrada INTEGER, preferencias TEXT NOT NULL DEFAULT '', creado INTEGER NOT NULL
) STRICT;
CREATE TABLE llaves_pared (
  id TEXT PRIMARY KEY, nombre TEXT NOT NULL, huella BLOB NOT NULL UNIQUE, preferencias TEXT NOT NULL DEFAULT '',
  creada INTEGER NOT NULL, ultima INTEGER, revocada INTEGER
) STRICT;
-- Solo la huella (SHA-256) del secreto de la cookie: quien lea la base no puede entrar con ella.
CREATE TABLE sesiones (
  id TEXT PRIMARY KEY, huella BLOB NOT NULL UNIQUE, usuario TEXT REFERENCES usuarios (id) ON DELETE CASCADE,
  llave TEXT REFERENCES llaves_pared (id) ON DELETE CASCADE, desde TEXT NOT NULL, aparato TEXT NOT NULL, inicio INTEGER NOT NULL, ultima INTEGER NOT NULL,
  CHECK ((usuario IS NULL) <> (llave IS NULL))
) STRICT;
CREATE INDEX sesiones_ultima ON sesiones (ultima);
CREATE TABLE asientos (
  n INTEGER PRIMARY KEY, cuando TEXT NOT NULL, quien TEXT NOT NULL, desde TEXT NOT NULL, que TEXT NOT NULL, objeto TEXT, antes TEXT, despues TEXT,
  ok INTEGER NOT NULL, detalle TEXT NOT NULL, hash TEXT NOT NULL
) STRICT;
CREATE TRIGGER asientos_no_cambia BEFORE UPDATE ON asientos BEGIN SELECT RAISE(ABORT, 'la bitácora no se edita'); END;
CREATE TRIGGER asientos_no_borra BEFORE DELETE ON asientos BEGIN SELECT RAISE(ABORT, 'la bitácora no se borra'); END;
CREATE TABLE ajustes (clave TEXT PRIMARY KEY, valor TEXT NOT NULL) STRICT;
