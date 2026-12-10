# collector, executor and discovery: a static binary and the health check. No shell, no packages. The site configuration is mounted.
# build.sh passes BASE: the same image already stored on the laptop, of the architecture at hand (it never downloads anything)
ARG BASE=gcr.io/distroless/static-debian13@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
FROM ${BASE}
ARG SERVICE
COPY health /health
COPY ${SERVICE} /servicio
USER 65532
ENTRYPOINT ["/servicio"]
