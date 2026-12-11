# shellcheck shell=bash
# Tonatiuh's build limits. Usage: source release/env.sh   (it touches no one else's cache or Go projects)
case "${HOME:-}" in /?*) ;; *) echo "env.sh: HOME is empty or odd; stopping" >&2; return 1;; esac
export TONATIUH_CACHE="$HOME/.cache/tonatiuh-producto"
export GOCACHE="$TONATIUH_CACHE/go" GOMODCACHE="$TONATIUH_CACHE/mod" GOTMPDIR="$TONATIUH_CACHE/tmp"
export GOFLAGS="-p=4 -trimpath" GOMAXPROCS=4 GOMEMLIMIT=2GiB GOTOOLCHAIN=go1.27.5   # pinned: fetched once from the Go proxy, its checksum verified by sumdb
export npm_config_cache="$TONATIUH_CACHE/npm" NODE_OPTIONS="--max-old-space-size=2048"
mkdir -p "$GOCACHE" "$GOMODCACHE" "$GOTMPDIR"
