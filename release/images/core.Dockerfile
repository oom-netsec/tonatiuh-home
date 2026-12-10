# The core also carries the IEEE vendor list (Debian's ieee-data package, pinned by hash).
# build.sh passes BASE: the same image already stored on the laptop, of the architecture at hand (it never downloads anything)
ARG BASE=gcr.io/distroless/static-debian13@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
FROM ${BASE}
COPY health /health
COPY oui.txt /usr/share/ieee-data/oui.txt
COPY core /servicio
# age: «tonatiuh backup» uses it to encrypt (docker run --entrypoint /age)
COPY age /age
USER 65532
ENTRYPOINT ["/servicio"]
