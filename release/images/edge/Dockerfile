# Caddy built by us (release/tools/caddy): the official one carries a file capability and does not start with cap_drop ALL.
# build.sh passes BASE: the same image already stored on the laptop, of the architecture at hand (it never downloads anything)
ARG BASE=gcr.io/distroless/static-debian13@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
FROM ${BASE}
COPY health caddy /
COPY install /sitio-instalar
COPY Caddyfile /etc/tonatiuh/Caddyfile
COPY sitio /sitio
ENV XDG_DATA_HOME=/data XDG_CONFIG_HOME=/tmp
USER 65532
# adapted at startup with IP_LAN, NAME and HTTPS_COLON from the environment
ENTRYPOINT ["/caddy", "run", "--config", "/etc/tonatiuh/Caddyfile", "--adapter", "caddyfile"]
