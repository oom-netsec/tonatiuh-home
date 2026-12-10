# The same version 1.9.9 as today, built here with current Go and fixed dependencies (release/tools/go2rtc): the official binary
# comes from an old Go: govulncheck counts more than 60 findings on it (2026-11-30) and one on ours (ADR 0010). Without its image's ffmpeg, Python and shell.
# umask 007: only its group (edge and collector) can reach the 0770 socket.
# build.sh passes BASE: the same image already stored on the laptop, of the architecture at hand (it never downloads anything)
ARG BASE=gcr.io/distroless/static-debian13@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
FROM ${BASE}
COPY go2rtc /go2rtc
COPY health /health
COPY go2rtc.yaml /etc/go2rtc.yaml
# the first -config is where it writes the streams added at runtime: memory, never the SD card (they carry passwords); the collector puts them back at startup
USER 65532
ENTRYPOINT ["/health", "run", "007", "/go2rtc", "-config", "/tmp/go2rtc.yaml", "-config", "/etc/go2rtc.yaml", "-config", "/run/secrets/cameras.yaml"]
