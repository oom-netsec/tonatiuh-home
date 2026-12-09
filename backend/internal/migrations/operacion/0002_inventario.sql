-- Inventario: equipos, interfaces (la MAC es la identidad), enlaces, diagramas y revisiones.
CREATE TABLE equipos (
  id TEXT PRIMARY KEY, nombre TEXT NOT NULL, tipo TEXT NOT NULL, icono TEXT NOT NULL, modelo TEXT NOT NULL, dueno TEXT NOT NULL, notas TEXT NOT NULL,
  etapa TEXT NOT NULL CHECK (etapa IN ('nuevo','aprobado','en_uso','retirado')), lugar TEXT, vigilancia TEXT NOT NULL, rol_red TEXT NOT NULL, flujos TEXT NOT NULL,
  reemplaza_a TEXT, etapa_previa TEXT, revision INTEGER NOT NULL
) STRICT;
CREATE TABLE interfaces (
  id TEXT PRIMARY KEY, equipo TEXT NOT NULL REFERENCES equipos (id) ON DELETE CASCADE, mac TEXT, modo_ip TEXT NOT NULL CHECK (modo_ip IN ('fija','reserva','dhcp','ninguna')),
  ip_esperada TEXT, orden INTEGER NOT NULL
) STRICT;
CREATE INDEX interfaces_equipo ON interfaces (equipo);
CREATE INDEX interfaces_mac ON interfaces (mac);
CREATE TABLE enlaces (
  id TEXT PRIMARY KEY, a TEXT NOT NULL REFERENCES equipos (id) ON DELETE CASCADE, a_puerto TEXT, b TEXT NOT NULL REFERENCES equipos (id) ON DELETE CASCADE, b_puerto TEXT,
  tipo TEXT NOT NULL CHECK (tipo IN ('cable','wifi','logico')), origen TEXT NOT NULL CHECK (origen IN ('manual','descubierto'))
) STRICT;
CREATE TABLE diagramas (id TEXT PRIMARY KEY, titulo TEXT NOT NULL, revision INTEGER NOT NULL, nodos TEXT NOT NULL, grupos TEXT NOT NULL) STRICT;
CREATE TABLE pisos (id TEXT PRIMARY KEY, orden INTEGER NOT NULL, titulo TEXT NOT NULL, altura_cm INTEGER NOT NULL, muros TEXT NOT NULL, cuartos TEXT NOT NULL) STRICT;
-- Un cambio que toca varios objetos (un reemplazo) comparte grupo y se deshace entero. deshace = el grupo que este grupo deshizo.
CREATE TABLE revisiones (
  n INTEGER PRIMARY KEY AUTOINCREMENT, id TEXT NOT NULL UNIQUE, grupo TEXT NOT NULL, cuando INTEGER NOT NULL, quien TEXT NOT NULL, objeto TEXT NOT NULL CHECK (objeto IN ('equipo','enlace','diagrama')),
  objeto_id TEXT NOT NULL, resumen TEXT NOT NULL, antes TEXT, despues TEXT, deshecha INTEGER NOT NULL DEFAULT 0, deshace TEXT
) STRICT;
CREATE INDEX revisiones_objeto ON revisiones (objeto, objeto_id, n);
CREATE INDEX revisiones_grupo ON revisiones (grupo);
