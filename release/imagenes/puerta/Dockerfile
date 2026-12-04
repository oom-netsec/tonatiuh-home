# Caddy compilado por nosotros (release/herramientas/caddy): el oficial trae una capacidad en el archivo y con cap_drop ALL no arranca.
FROM gcr.io/distroless/static-debian13@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY salud caddy /
COPY instalar /sitio-instalar
COPY sitio /sitio
ENV XDG_DATA_HOME=/data XDG_CONFIG_HOME=/tmp
USER 65532
ENTRYPOINT ["/caddy", "run", "--config", "/etc/tonatiuh/caddy.json"]
