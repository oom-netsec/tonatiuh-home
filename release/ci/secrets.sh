#!/bin/bash
# Looks for secrets in the WHOLE history. A real false positive gets its fingerprint (tied to its commit)
# in .gitleaksignore with its reason, reviewed in the PR.
set -euo pipefail
HERE=$(dirname "$(readlink -f "$0")"); repo=$(readlink -f "${1:-$HERE/../..}")
[ "$(git -C "$repo" rev-parse --is-shallow-repository)" = false ] || { echo "incomplete history: cannot claim there are no secrets"; exit 1; }
"$("$HERE/../tools/fetch.sh" gitleaks)" git --redact --no-banner --exit-code 1 --gitleaks-ignore-path "$repo" "$repo"
