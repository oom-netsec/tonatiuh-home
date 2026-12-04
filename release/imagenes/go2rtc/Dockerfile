# La misma versión 1.9.9 de hoy, compilada aquí con Go actual y dependencias corregidas (release/herramientas/go2rtc): el binario oficial
# viene de un Go viejo: govulncheck le cuenta más de 60 avisos (2026-11-30) y al nuestro, uno (ADR 0010). Sin el ffmpeg, Python y shell de su imagen.
# umask 007: el socket 0770 solo lo alcanza su grupo (puerta y recolector).
# construir.sh pasa BASE: la misma imagen ya guardada en la laptop, de la arquitectura que toca (nunca baja nada)
ARG BASE=gcr.io/distroless/static-debian13@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
FROM ${BASE}
COPY go2rtc /go2rtc
COPY salud /salud
COPY go2rtc.yaml /etc/go2rtc.yaml
# el primer -config es donde anota los flujos que le ponen en caliente: memoria, nunca la SD (lleva contraseñas); el recolector los repone al arrancar
USER 65532
ENTRYPOINT ["/salud", "ejecutar", "007", "/go2rtc", "-config", "/tmp/go2rtc.yaml", "-config", "/etc/go2rtc.yaml", "-config", "/run/secretos/camaras.yaml"]
