#!/bin/bash
# Looks for secrets in the WHOLE history. A real false positive gets its fingerprint (tied to its commit)
# in .gitleaksignore with its reason, reviewed in the PR.
set -euo pipefail
HERE=$(dirname "$(readlink -f "$0")"); repo=$(readlink -f "${1:-$HERE/../..}")
[ "$(git -C "$repo" rev-parse --is-shallow-repository)" = false ] || { echo "incomplete history: cannot claim there are no secrets"; exit 1; }
gl=$("$HERE/../tools/fetch.sh" gitleaks); t=$(mktemp -d); trap 'rm -rf "$t"' EXIT
# each commit with its parent's .gitleaks.toml, as the guardian judges it (verification 0.4, VN2): an exemption removed later still
# covers the commits it was written for, and one a commit adds never covers that commit. One gitleaks run per distinct config.
git -C "$repo" rev-list --all | while read -r c; do echo "$(git -C "$repo" rev-parse -q --verify "$c^1:.gitleaks.toml" 2>/dev/null || echo none) $c"; done | sort >"$t/by-conf"
rc=0
for k in $(cut -d' ' -f1 "$t/by-conf" | uniq); do
  if [ "$k" = none ]; then printf '[extend]\nuseDefault = true\n' >"$t/$k.toml"   # no list in the parent: the default rules only
  else git -C "$repo" cat-file blob "$k" >"$t/$k.toml"; fi
  conf=(-c "$t/$k.toml")
  # no trailing space in --log-opts: gitleaks would scan nothing
  "$gl" git --redact --no-banner --exit-code 1 --gitleaks-ignore-path "$repo" "${conf[@]}" \
    --log-opts="--no-walk $(awk -v k="$k" '$1 == k { print $2 }' "$t/by-conf" | paste -sd' ')" "$repo" || rc=1
done
exit "$rc"
