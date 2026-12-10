-- Estado de cada equipo y desde cuándo: sobrevive a un reinicio.
CREATE TABLE estados (equipo TEXT PRIMARY KEY, estado TEXT NOT NULL, desde INTEGER NOT NULL) STRICT, WITHOUT ROWID;
-- Caídas de internet (módem responde, internet no, 1 minuto o más): se cuentan 7 y 30 días y la última.
CREATE TABLE caidas_internet (inicio INTEGER PRIMARY KEY, fin INTEGER NOT NULL) STRICT, WITHOUT ROWID;
