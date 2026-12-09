-- Muestras como tramos: mientras nada cambie más que su tolerancia, se alarga «hasta» en vez de guardar otra fila.
CREATE TABLE muestras (
  mac TEXT NOT NULL, desde INTEGER NOT NULL, hasta INTEGER NOT NULL, ap TEXT NOT NULL, ssid TEXT NOT NULL, banda TEXT NOT NULL, canal INTEGER NOT NULL,
  rssi INTEGER NOT NULL, snr INTEGER NOT NULL, mbps INTEGER NOT NULL, ip TEXT NOT NULL, PRIMARY KEY (mac, desde)
) STRICT, WITHOUT ROWID;
CREATE INDEX muestras_hasta ON muestras (hasta);
CREATE TABLE eventos (ts INTEGER NOT NULL, tipo TEXT NOT NULL, objeto TEXT NOT NULL, de TEXT, a TEXT) STRICT;
CREATE INDEX eventos_ts ON eventos (ts);
CREATE INDEX eventos_objeto ON eventos (objeto, ts);
CREATE TABLE vistos (mac TEXT PRIMARY KEY, primera INTEGER NOT NULL, ultima INTEGER NOT NULL, ip TEXT NOT NULL, donde TEXT NOT NULL) STRICT, WITHOUT ROWID;
CREATE TABLE presentes (mac TEXT PRIMARY KEY, ap TEXT NOT NULL) STRICT, WITHOUT ROWID;
CREATE TABLE puertos_muestras (
  puerto TEXT NOT NULL, ts INTEGER NOT NULL, segundos INTEGER NOT NULL, entrada_bps INTEGER NOT NULL, salida_bps INTEGER NOT NULL,
  errores INTEGER NOT NULL, descartes INTEGER NOT NULL, PRIMARY KEY (puerto, ts)
) STRICT, WITHOUT ROWID;
CREATE INDEX puertos_muestras_ts ON puertos_muestras (ts);
CREATE TABLE puertos_estado (puerto TEXT PRIMARY KEY, estado TEXT NOT NULL, mbps INTEGER NOT NULL, poe TEXT) STRICT, WITHOUT ROWID;
CREATE TABLE mac_puerto (mac TEXT PRIMARY KEY, puerto TEXT NOT NULL, primera INTEGER NOT NULL, ultima INTEGER NOT NULL) STRICT, WITHOUT ROWID;
-- Equipos de presencia vistos en un puerto de orilla (detrás del TP-Link), también como tramos.
CREATE TABLE muestras_cable (mac TEXT NOT NULL, desde INTEGER NOT NULL, hasta INTEGER NOT NULL, puerto TEXT NOT NULL, PRIMARY KEY (mac, desde)) STRICT, WITHOUT ROWID;
CREATE INDEX muestras_cable_hasta ON muestras_cable (hasta);
CREATE TABLE metricas (clave TEXT NOT NULL, desde INTEGER NOT NULL, hasta INTEGER NOT NULL, valor REAL NOT NULL, PRIMARY KEY (clave, desde)) STRICT, WITHOUT ROWID;
CREATE INDEX metricas_hasta ON metricas (hasta);
CREATE TABLE metricas_hora (
  clave TEXT NOT NULL, ts INTEGER NOT NULL, min REAL NOT NULL, prom REAL NOT NULL, max REAL NOT NULL, segundos INTEGER NOT NULL, PRIMARY KEY (clave, ts)
) STRICT, WITHOUT ROWID;
CREATE INDEX metricas_hora_ts ON metricas_hora (ts);
