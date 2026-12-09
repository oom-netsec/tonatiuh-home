-- Origen «semanal» (era «mensual», que nunca lo fue), el dibujo del plano y los aparatos desde los que ya entró cada cuenta.
CREATE TABLE respaldos_nueva (
  equipo TEXT NOT NULL, id TEXT NOT NULL, archivo TEXT NOT NULL, tipo TEXT NOT NULL CHECK (tipo IN ('texto','json','binario')), bytes INTEGER NOT NULL,
  tomado INTEGER NOT NULL, origen TEXT NOT NULL CHECK (origen IN ('boton','semanal','subido')), suma TEXT NOT NULL, PRIMARY KEY (equipo, id)
) STRICT, WITHOUT ROWID;
INSERT INTO respaldos_nueva SELECT equipo, id, archivo, tipo, bytes, tomado, CASE origen WHEN 'mensual' THEN 'semanal' ELSE origen END, suma FROM respaldos;
DROP TABLE respaldos;
ALTER TABLE respaldos_nueva RENAME TO respaldos;
ALTER TABLE pisos ADD COLUMN dibujo TEXT NOT NULL DEFAULT '{}';
CREATE TABLE aparatos (usuario TEXT NOT NULL REFERENCES usuarios (id) ON DELETE CASCADE, desde TEXT NOT NULL, ultima INTEGER NOT NULL, PRIMARY KEY (usuario, desde)) STRICT, WITHOUT ROWID;
