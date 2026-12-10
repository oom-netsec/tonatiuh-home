-- Qué archivos viejos ya se trajeron (por su huella): repetir una importación no duplica nada.
CREATE TABLE importaciones (huella TEXT PRIMARY KEY, que TEXT NOT NULL, cuando INTEGER NOT NULL) STRICT, WITHOUT ROWID;
