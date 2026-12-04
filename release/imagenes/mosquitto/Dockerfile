# La misma versión que hoy corre. Se copia entera a una imagen vacía para quitarle sus VOLUME (dejarían volúmenes anónimos en cada arranque).
# construir.sh pasa BASE: la misma imagen ya guardada en la laptop, de la arquitectura que toca (nunca baja nada)
ARG BASE=docker.io/library/eclipse-mosquitto:2.0.20@sha256:21421af7b32bf9ce508e9090c8eb13bb81f410ca778dc205506180a6f862d0eb
FROM ${BASE} AS origen
FROM scratch
COPY --from=origen / /
COPY salud /salud
COPY mosquitto.conf vigilante.sh /etc/tonatiuh/
# del usuario con que corre (compose) y de nadie más: mosquitto avisa si otros pueden leerla y las versiones siguientes se niegan
COPY --chown=2006:2006 --chmod=0700 acl /etc/tonatiuh/
USER 65532
# el vigilante arranca mosquitto y lo recarga cuando el núcleo cambia agentes o certificado (sh de la imagen de origen)
ENTRYPOINT ["/bin/sh", "/etc/tonatiuh/vigilante.sh"]
