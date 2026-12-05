# El núcleo, además, trae la lista de fabricantes del IEEE (paquete ieee-data de Debian, por hash).
# construir.sh pasa BASE: la misma imagen ya guardada en la laptop, de la arquitectura que toca (nunca baja nada)
ARG BASE=gcr.io/distroless/static-debian13@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
FROM ${BASE}
COPY salud /salud
COPY oui.txt /usr/share/ieee-data/oui.txt
COPY nucleo /servicio
# age: lo usa «tonatiuh respaldar» para cifrar (docker run --entrypoint /age)
COPY age /age
USER 65532
ENTRYPOINT ["/servicio"]
