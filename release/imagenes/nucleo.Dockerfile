# El núcleo, además, trae la lista de fabricantes del IEEE (paquete ieee-data de Debian, por hash).
FROM gcr.io/distroless/static-debian13@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY salud /salud
COPY oui.txt /usr/share/ieee-data/oui.txt
COPY nucleo /servicio
USER 65532
ENTRYPOINT ["/servicio"]
