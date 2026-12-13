#!/bin/bash
# Builds a version's package in release/output/<version>/: amd64 and arm64 images, SBOM, compose, configuration templates,
# install.sh, the CLI and SHA256SUMS; and the same package as release/output/tonatiuh-<version>.tar.gz, with its .sha256 next to it. Nothing leaves the laptop.
# Usage: build.sh [--arch amd64|arm64|all]   (default: all, both architectures; 0.3's --arq … todas still works until 1.0)
# The images only copy files: nothing foreign runs and no emulation is needed. The base images come from what podman already
# stores (by digest and architecture); if one is missing it stops: downloading it is the owner's decision.
set -euo pipefail
cd "$(dirname "$(readlink -f "$0")")/.."
# shellcheck source=env.sh
source release/env.sh
arches="amd64 arm64"
while [ $# -gt 0 ]; do case "$1" in
  --arch | --arq) case "${2:-}" in amd64|arm64) arches=$2;; all | todas) ;; *) echo "unknown architecture: ${2:-}" >&2; exit 2;; esac; shift 2;;
  *) sed -n '2,4p' "$0" >&2; exit 2;; esac; done
# TONATIUH_REPO_URL: the public repository's URL, ending in «/» (the core derives its guides and «Report a device» links from it). It
# never lives in the tree; the maintainer keeps it next to the blocklist and rehearse.sh requires it. Without it (dev and CI builds)
# those fields are just absent. Checked before anything is built; never printed (its owner's handle is on the blocklist)
repo_url=${TONATIUH_REPO_URL:-}
[ -z "$repo_url" ] || [[ $repo_url =~ ^https://[A-Za-z0-9.-]+(/[A-Za-z0-9._~-]+){2,}/$ ]] ||
  { echo "TONATIUH_REPO_URL is not an https URL of a repository ending in «/» (letters, digits and . _ ~ - only)" >&2; exit 2; }
[ -z "$(git status --porcelain)" ] || { echo "uncommitted changes: a version is built from a commit" >&2; exit 1; }
for s in core collector executor discovery; do [ -d "backend/cmd/$s" ] || { echo "backend/cmd/$s is missing: build on top of the integration branch" >&2; exit 1; }; done
version=$(cat release/version); commit=$(git rev-parse HEAD); epoch=$(git log -1 --format=%ct)
LABEL=tonatiuh-product
output=release/output/$version; rm -rf "${output:?}"; mkdir -p "$output/sbom" "$output/config"; output_abs=$PWD/$output
# the temporary folder keeps its name: clean.sh looks for «/tmp/construir.» in what is published
T=$(mktemp -d "$TONATIUH_CACHE/tmp/construir.XXXXXX")
built=()
finish() { [ ${#built[@]} -eq 0 ] || podman rmi -f "${built[@]}" >/dev/null 2>&1 || true; rm -rf "${T:?}"; }
trap finish EXIT
echo "== $version ($arches) from ${commit:0:10}"

# base <reference with digest> <arch>: the image of that architecture already stored, by its ID (with --pull=never, podman does not
# resolve the multi-architecture index to the one that has no name)
base() {
  local digest=${1##*@} id a
  for id in $(podman images --all --no-trunc --format '{{.ID}} {{.Digest}}' | awk -v d="$digest" '$2 == d { print $1 }'); do
    a=$(podman image inspect "$id" --format '{{.Architecture}}')
    [ "$a" = "$2" ] && { echo "$id"; return; }
  done
  echo "base image $1 for $2 is not in podman: downloading it needs the owner's permission" >&2; return 1
}
from() { sed -n 's/^ARG BASE=//p' "$1"; }

# 1. the site (the same for both architectures)
(cd frontend && npm ci --no-fund --silent && npm run build)
cp -r frontend/build "$T/sitio"; node release/ci/budget.mjs "$T/sitio" 200; node release/precompress.mjs "$T/sitio"
cp -r release/images/edge/install release/images/edge/Caddyfile release/images/go2rtc/go2rtc.yaml release/images/mosquitto/{mosquitto.conf,acl,watcher.sh} "$T/"
cp "$(release/tools/fetch.sh oui)" "$T/oui.txt"
# the Caddyfile is adapted at startup: here we check that it can be, with example values
(cd release/tools/caddy && go build -trimpath -mod=readonly -o "$T/caddy-here" github.com/caddyserver/caddy/v2/cmd/caddy)
IP_LAN=192.0.2.10 NAME=tonatiuh.local HTTPS_COLON="" "$T/caddy-here" adapt --config "$T/Caddyfile" --adapter caddyfile >/dev/null 2>"$T/warnings" ||
  { cat "$T/warnings" >&2; exit 1; }
rm "$T/caddy-here"

# 2. per architecture: static binaries and images
for arch in $arches; do
  export CGO_ENABLED=0 GOOS=linux GOARCH=$arch
  (cd release/tools/health && go build -trimpath -ldflags '-s -w' -o "$T/health" .)
  (cd release/tools/caddy && go build -trimpath -mod=readonly -ldflags '-s -w' -o "$T/caddy" github.com/caddyserver/caddy/v2/cmd/caddy)
  (cd release/tools/go2rtc && go build -trimpath -mod=readonly -ldflags '-s -w' -o "$T/go2rtc" github.com/AlexxIT/go2rtc)
  (cd release/tools/age && go build -trimpath -mod=readonly -ldflags '-s -w' -o "$T/age" filippo.io/age/cmd/age)   # encrypts «tonatiuh backup»
  for s in core collector executor discovery; do
    (cd backend && go build -trimpath -ldflags "-s -w -X tonatiuh/backend/internal/bootstrap.Version=$version -X tonatiuh/backend/internal/bootstrap.Commit=${commit:0:10}${repo_url:+ -X tonatiuh/backend/internal/bootstrap.Repo=$repo_url}" -o "$T/$s" "./cmd/$s")
  done
  find "$T" -type d -exec chmod 755 {} +; find "$T" -type f -exec chmod u=rw,go=r {} +; chmod 755 "$T"/{health,caddy,go2rtc,age,core,collector,executor,discovery}
  images=()
  build_image() { # service, Dockerfile
    local b; b=$(base "$(from "$2")" "$arch")
    podman build -q --platform "linux/$arch" --pull=never --layers=false --timestamp "$epoch" --build-arg "BASE=$b" --build-arg "SERVICE=$1" \
      --label "project=$LABEL" --label "org.opencontainers.image.version=$version" --label "org.opencontainers.image.revision=$commit" \
      -t "$LABEL/$1:$version" -f "$2" "$T" >/dev/null
    built+=("localhost/$LABEL/$1:$version"); images+=("localhost/$LABEL/$1:$version"); echo "  ✓ $arch $LABEL/$1"
  }
  build_image edge release/images/edge/Dockerfile
  if [ "$arch" = "$(go env GOHOSTARCH)" ]; then   # the CA that /ca.crt hands out is where the Caddyfile looks for it
    c=$(podman run -d --label "project=$LABEL" --network none --user 0 -e IP_LAN=192.0.2.10 -e NAME=tonatiuh.local -e HTTPS_COLON= "$LABEL/edge:$version")
    sleep 5; ca=$(sed -n 's/^[[:space:]]*root \* \(\/data\/pki[^ ]*\)$/\1/p' release/images/edge/Caddyfile)/root.crt
    podman cp "$c:$ca" "$T/ca.crt" >/dev/null 2>&1 && ok=1 || ok=; podman rm -f "$c" >/dev/null
    [ -n "$ok" ] || { echo "the edge does not leave its CA at $ca, which is what /ca.crt hands out" >&2; exit 1; }
    rm "$T/ca.crt"; echo "  ✓ the edge creates its CA where /ca.crt looks for it"
  fi
  build_image core release/images/core.Dockerfile
  for s in collector executor discovery; do build_image "$s" release/images/service.Dockerfile; done
  build_image go2rtc release/images/go2rtc/Dockerfile
  build_image mosquitto release/images/mosquitto/Dockerfile
  podman save -q --format docker-archive -m -o "$T/images.tar" "${images[@]}"
  # podman names them localhost/…; docker and podman load them without that prefix
  python3 -I release/rename_images.py "$T/images.tar" "$T/images-$arch.tar" "$output/images-$arch.txt"
  gzip -n -9 -f "$T/images-$arch.tar"; rm "$T/images.tar"
  syft=$(release/tools/fetch.sh syft)
  for i in "${images[@]}"; do n=${i##*/}; podman save -q --format docker-archive -o "$T/one.tar" "$i"
    # with their own name and version: without them, syft names the document after the tar's local path (the builder's $HOME)
    SYFT_CHECK_FOR_APP_UPDATE=false "$syft" scan -q --source-name "tonatiuh-product/${n%%:*}" --source-version "$version" \
      "docker-archive:$T/one.tar" -o "spdx-json=$output/sbom/${n%%:*}-$arch.spdx.json"; rm "$T/one.tar"
    python3 -I release/sbom_pinned.py "$output/sbom/${n%%:*}-$arch.spdx.json" "$epoch" "${n%%:*}" "$version" "$arch"; done   # the same SBOM from the same commit
  podman rmi -f "${images[@]}" >/dev/null; built=()   # they stay in the package; the next architecture uses the same names
done
# a single file with the images of every architecture; install.sh loads its own
(cd "$T" && tar --sort=name --mtime="@$epoch" --owner=0 --group=0 --numeric-owner -cf "$output_abs/tonatiuh-images-$version.tar" images-*.tar.gz)

# 3. everything else that ships
cp release/compose/compose.yml release/compose/compose.tftp.yml release/install.sh release/tonatiuh "$output/"
cp release/site/{core,collector,executor,discovery}.json "$output/config/"
printf 'version=%s\ncommit=%s\narchitectures=%s\n' "$version" "$commit" "$arches" >"$output/version.txt"
chmod -R u=rwX,go=rX "$output"; chmod 755 "$output/install.sh" "$output/tonatiuh"
(cd "$output" && find . -type f ! -name SHA256SUMS -printf '%P\0' | sort -z | xargs -0 sha256sum) >"$T/sums"; mv "$T/sums" "$output/SHA256SUMS"
tar -C release/output --sort=name --mtime="@$epoch" --owner=0 --group=0 --numeric-owner -cf - "$version" | gzip -n -9 >"release/output/tonatiuh-$version.tar.gz"   # -n: no time in the gzip
# nothing from this laptop and no build paths in what is published (inside the tars too)
release/clean.sh "release/output/tonatiuh-$version.tar.gz" || { echo "the package carries something from this laptop: it is not published" >&2; rm -f "release/output/tonatiuh-$version.tar.gz"; exit 1; }
# the package's sum, next to it, for the Release: whoever downloads it checks it with «sha256sum -c tonatiuh-<version>.tar.gz.sha256»
(cd release/output && sha256sum "tonatiuh-$version.tar.gz" >"tonatiuh-$version.tar.gz.sha256")
# get.sh for this repository's Releases (design 0.5 §2): only with the repository URL, which never lives in the tree
[ -z "$repo_url" ] || release/tools/get-for.sh release/get.sh - "${repo_url}releases" >release/output/get.sh
echo "$output ($(du -sh "$output" | cut -f1)), release/output/tonatiuh-$version.tar.gz and its .sha256"
