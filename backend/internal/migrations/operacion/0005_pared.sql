-- 0.2, Pared: las medidas de cada piso (las que estiran la imagen de fondo) y lo que se sabe de su fondo (el archivo va aparte).
ALTER TABLE pisos ADD COLUMN ancho_cm INTEGER;
ALTER TABLE pisos ADD COLUMN fondo_cm INTEGER;
ALTER TABLE pisos ADD COLUMN fondo TEXT;
