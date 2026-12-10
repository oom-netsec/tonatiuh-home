# The same version that runs today. It is copied whole into an empty image to drop its VOLUMEs (they would leave anonymous volumes on every start).
# build.sh passes BASE: the same image already stored on the laptop, of the architecture at hand (it never downloads anything)
ARG BASE=docker.io/library/eclipse-mosquitto:2.0.20@sha256:21421af7b32bf9ce508e9090c8eb13bb81f410ca778dc205506180a6f862d0eb
FROM ${BASE} AS upstream
FROM scratch
COPY --from=upstream / /
COPY health /health
COPY mosquitto.conf watcher.sh /etc/tonatiuh/
# owned by the user it runs as (compose) and no one else: mosquitto warns if others can read it, and later versions refuse it
COPY --chown=2006:2006 --chmod=0700 acl /etc/tonatiuh/
USER 65532
# the watcher starts mosquitto and reloads it when the core changes agents or the certificate (sh from the upstream image)
ENTRYPOINT ["/bin/sh", "/etc/tonatiuh/watcher.sh"]
