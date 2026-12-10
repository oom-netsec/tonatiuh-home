-- 0.4: everything in English. No CHECK lists here, so tables and columns are only renamed; stored values (event types and states,
-- metric keys) are rewritten by the Go step that runs right after this file, in the same transaction.
ALTER TABLE muestras RENAME TO samples;
ALTER TABLE samples RENAME COLUMN desde TO since;
ALTER TABLE samples RENAME COLUMN hasta TO until;
ALTER TABLE samples RENAME COLUMN banda TO band;
ALTER TABLE samples RENAME COLUMN canal TO channel;
DROP INDEX muestras_hasta;
CREATE INDEX samples_until ON samples (until);

ALTER TABLE eventos RENAME TO events;
ALTER TABLE events RENAME COLUMN tipo TO type;
ALTER TABLE events RENAME COLUMN objeto TO object;
ALTER TABLE events RENAME COLUMN de TO from_value;
ALTER TABLE events RENAME COLUMN a TO to_value;
DROP INDEX eventos_ts;
DROP INDEX eventos_objeto;
CREATE INDEX events_ts ON events (ts);
CREATE INDEX events_object ON events (object, ts);

ALTER TABLE vistos RENAME TO seen;
ALTER TABLE seen RENAME COLUMN primera TO first;
ALTER TABLE seen RENAME COLUMN ultima TO last;
ALTER TABLE seen RENAME COLUMN donde TO location;

ALTER TABLE presentes RENAME TO present;

ALTER TABLE puertos_muestras RENAME TO port_samples;
ALTER TABLE port_samples RENAME COLUMN puerto TO port;
ALTER TABLE port_samples RENAME COLUMN segundos TO seconds;
ALTER TABLE port_samples RENAME COLUMN entrada_bps TO in_bps;
ALTER TABLE port_samples RENAME COLUMN salida_bps TO out_bps;
ALTER TABLE port_samples RENAME COLUMN errores TO errors;
ALTER TABLE port_samples RENAME COLUMN descartes TO discards;
DROP INDEX puertos_muestras_ts;
CREATE INDEX port_samples_ts ON port_samples (ts);

ALTER TABLE puertos_estado RENAME TO port_state;
ALTER TABLE port_state RENAME COLUMN puerto TO port;
ALTER TABLE port_state RENAME COLUMN estado TO state;

ALTER TABLE mac_puerto RENAME TO mac_port;
ALTER TABLE mac_port RENAME COLUMN puerto TO port;
ALTER TABLE mac_port RENAME COLUMN primera TO first;
ALTER TABLE mac_port RENAME COLUMN ultima TO last;

ALTER TABLE muestras_cable RENAME TO cable_samples;
ALTER TABLE cable_samples RENAME COLUMN desde TO since;
ALTER TABLE cable_samples RENAME COLUMN hasta TO until;
ALTER TABLE cable_samples RENAME COLUMN puerto TO port;
DROP INDEX muestras_cable_hasta;
CREATE INDEX cable_samples_until ON cable_samples (until);

ALTER TABLE metricas RENAME TO metrics;
ALTER TABLE metrics RENAME COLUMN clave TO key;
ALTER TABLE metrics RENAME COLUMN desde TO since;
ALTER TABLE metrics RENAME COLUMN hasta TO until;
ALTER TABLE metrics RENAME COLUMN valor TO value;
DROP INDEX metricas_hasta;
CREATE INDEX metrics_until ON metrics (until);

ALTER TABLE metricas_hora RENAME TO hourly_metrics;
ALTER TABLE hourly_metrics RENAME COLUMN clave TO key;
ALTER TABLE hourly_metrics RENAME COLUMN prom TO avg;
ALTER TABLE hourly_metrics RENAME COLUMN segundos TO seconds;
DROP INDEX metricas_hora_ts;
CREATE INDEX hourly_metrics_ts ON hourly_metrics (ts);

ALTER TABLE estados RENAME TO states;
ALTER TABLE states RENAME COLUMN equipo TO device;
ALTER TABLE states RENAME COLUMN estado TO state;
ALTER TABLE states RENAME COLUMN desde TO since;

ALTER TABLE caidas_internet RENAME TO internet_outages;
ALTER TABLE internet_outages RENAME COLUMN inicio TO start;
ALTER TABLE internet_outages RENAME COLUMN fin TO end;

ALTER TABLE importaciones RENAME TO imports;
ALTER TABLE imports RENAME COLUMN huella TO fingerprint;
ALTER TABLE imports RENAME COLUMN que TO what;
ALTER TABLE imports RENAME COLUMN cuando TO at;
