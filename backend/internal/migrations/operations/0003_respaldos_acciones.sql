-- Respaldos (los archivos van en disco, 600) y acciones hechas en la red.
CREATE TABLE respaldos (
  equipo TEXT NOT NULL, id TEXT NOT NULL, archivo TEXT NOT NULL, tipo TEXT NOT NULL CHECK (tipo IN ('texto','json','binario')), bytes INTEGER NOT NULL,
  tomado INTEGER NOT NULL, origen TEXT NOT NULL CHECK (origen IN ('boton','mensual','subido')), suma TEXT NOT NULL, PRIMARY KEY (equipo, id)
) STRICT, WITHOUT ROWID;
CREATE TABLE respaldo_intentos (equipo TEXT PRIMARY KEY, cuando INTEGER NOT NULL, ok INTEGER NOT NULL) STRICT, WITHOUT ROWID;
CREATE TABLE acciones (
  n INTEGER PRIMARY KEY AUTOINCREMENT, id TEXT NOT NULL UNIQUE, accion TEXT NOT NULL, puerto TEXT, fase TEXT NOT NULL CHECK (fase IN ('en_curso','hecha','fallo')),
  antes TEXT, despues TEXT, detalle TEXT NOT NULL, inicio INTEGER NOT NULL, fin INTEGER, quien TEXT NOT NULL, desde TEXT NOT NULL
) STRICT;
