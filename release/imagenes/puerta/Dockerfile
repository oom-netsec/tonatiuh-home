# Caddy compilado por nosotros (release/herramientas/caddy): el oficial trae una capacidad en el archivo y con cap_drop ALL no arranca.
# construir.sh pasa BASE: la misma imagen ya guardada en la laptop, de la arquitectura que toca (nunca baja nada)
ARG BASE=gcr.io/distroless/static-debian13@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
FROM ${BASE}
COPY salud caddy /
COPY instalar /sitio-instalar
COPY Caddyfile /etc/tonatiuh/Caddyfile
COPY sitio /sitio
ENV XDG_DATA_HOME=/data XDG_CONFIG_HOME=/tmp
USER 65532
# se adapta al arrancar con IP_LAN, NOMBRE y DOS_PUNTOS_HTTPS del entorno
ENTRYPOINT ["/caddy", "run", "--config", "/etc/tonatiuh/Caddyfile", "--adapter", "caddyfile"]
