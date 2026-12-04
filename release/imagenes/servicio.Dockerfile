# nucleo, recolector y ejecutor: un binario estático y la prueba de vida. Sin shell ni paquetes. La configuración del sitio se monta.
# construir.sh pasa BASE: la misma imagen ya guardada en la laptop, de la arquitectura que toca (nunca baja nada)
ARG BASE=gcr.io/distroless/static-debian13@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
FROM ${BASE}
ARG SERVICIO
COPY salud /salud
COPY ${SERVICIO} /servicio
USER 65532
ENTRYPOINT ["/servicio"]
