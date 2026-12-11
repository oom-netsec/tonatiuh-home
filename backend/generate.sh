#!/bin/bash
# Generates internal/api/api.gen.go from contract/openapi.yaml and copies the contract files the backend embeds.
# With --check it fails if what is committed is not up to date.
set -euo pipefail
cd "$(dirname "$(readlink -f "$0")")"
if [ -f ../release/env.sh ]; then source ../release/env.sh; else source ../release/entorno.sh; fi # release-0.4 renamed it
GENERATOR=github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.9.0
T=$(mktemp -d); trap 'rm -rf "${T:?}"' EXIT
GOFLAGS="$GOFLAGS -mod=mod" go run "$GENERATOR" -config internal/api/generator.yaml -o "$T/api.gen.go" ../contract/openapi.yaml
gofmt -w "$T/api.gen.go"
grep -E '^connector\.(field|secret)\.' ../contract/texts/en.yaml >"$T/labels.yaml" # the labels of «Add device» (0.2), in the canonical language
if [ "${1:-}" = --check ]; then
  cmp -s "$T/api.gen.go" internal/api/api.gen.go || { echo "api.gen.go is out of date: run backend/generate.sh" >&2; exit 1; }
  cmp -s ../contract/openapi.yaml internal/api/openapi.yaml || { echo "openapi.yaml is out of date: run backend/generate.sh" >&2; exit 1; }
  cmp -s ../contract/templates.yaml internal/templates/templates.yaml || { echo "templates.yaml is out of date: run backend/generate.sh" >&2; exit 1; }
  cmp -s ../contract/connectors.yaml internal/connector/connectors.yaml || { echo "connectors.yaml is out of date: run backend/generate.sh" >&2; exit 1; }
  cmp -s ../contract/devices.yaml internal/devices/devices.yaml || { echo "devices.yaml is out of date: run backend/generate.sh" >&2; exit 1; }
  cmp -s "$T/labels.yaml" internal/connector/labels.yaml || { echo "labels.yaml is out of date: run backend/generate.sh" >&2; exit 1; }
  echo "api.gen.go up to date"
else
  cp "$T/api.gen.go" internal/api/api.gen.go
  cp ../contract/openapi.yaml internal/api/openapi.yaml
  cp ../contract/templates.yaml internal/templates/templates.yaml
  cp ../contract/connectors.yaml internal/connector/connectors.yaml
  cp ../contract/devices.yaml internal/devices/devices.yaml
  cp "$T/labels.yaml" internal/connector/labels.yaml
fi
