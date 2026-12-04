# shellcheck shell=bash
# Límites de compilación de Tonatiuh. Uso: source release/entorno.sh   (no toca la caché ni los proyectos Go de nadie más)
case "${HOME:-}" in /?*) ;; *) echo "entorno.sh: HOME vacío o raro; no se sigue" >&2; return 1;; esac
export TONATIUH_CACHE="$HOME/.cache/tonatiuh-producto"
export GOCACHE="$TONATIUH_CACHE/go" GOMODCACHE="$TONATIUH_CACHE/mod" GOTMPDIR="$TONATIUH_CACHE/tmp"
export GOFLAGS="-p=4 -trimpath" GOMAXPROCS=4 GOMEMLIMIT=2GiB GOTOOLCHAIN=local
export npm_config_cache="$TONATIUH_CACHE/npm" NODE_OPTIONS="--max-old-space-size=2048"
mkdir -p "$GOCACHE" "$GOMODCACHE" "$GOTMPDIR"
