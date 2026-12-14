#!/bin/bash
# Publishes a built docs site (site.mjs) into a checkout of the gh-pages branch, from the laptop: first the guardian with the blocklist
# (and gitleaks) over what was built; then v<version>/ is put in place and the root index.html updated if it is the newest stable one. Older versions are never
# touched: each release's pages stay at their path, which every installed version's «Help» links to. It commits; pushing is the
# owner's, with the command it prints. Nothing goes through Actions or holds a secret.
# Usage: publish.sh <built folder> <gh-pages checkout> <version>
# (only in tests, with TONATIUH_TEST=1: TONATIUH_GUARDIAN replaces the guardian; a blocklist with a term is needed all the same)
set -euo pipefail
built=${1:?usage: publish.sh <built folder> <gh-pages checkout> <version>}; pages=${2:?}; v=${3:?}
here=$(cd "$(dirname "$0")" && pwd)
[[ $v =~ ^[0-9]+\.[0-9]+\.[0-9]+(-rc\.[0-9]+)?$ ]] || { echo "not a version: $v" >&2; exit 2; }
[ -d "$built/v$v" ] && [ -f "$built/index.html" ] || { echo "$built has no v$v/ and index.html: build that version with site.mjs" >&2; exit 2; }
others=$(find "$built" -mindepth 1 -maxdepth 1 ! -name "v$v" ! -name index.html -printf '%f ')
[ -z "$others" ] || { echo "$built holds more than v$v/ and index.html ($others): nothing is published" >&2; exit 2; }
[ "$(git -C "$pages" rev-parse --abbrev-ref HEAD 2>/dev/null)" = gh-pages ] || { echo "$pages is not a checkout of gh-pages" >&2; exit 2; }
[ -z "$(git -C "$pages" status --porcelain)" ] || { echo "$pages has uncommitted changes" >&2; exit 2; }

# the guardian with the blocklist: the only gate there is (the gh-pages checkout has no hooks)
# in every mode: a list that is missing, unreadable or has no term would let the guardian look for nothing (the guardian's own rule for terms)
TONATIUH_BLOCKLIST=${TONATIUH_BLOCKLIST:-${TONATIUH_LISTA_NEGRA:-}}
grep -q -v '^[[:space:]]*\(#\|$\)' "$TONATIUH_BLOCKLIST" 2>/dev/null ||   # a missing, unreadable or term-less list fails grep
  { echo "missing TONATIUH_BLOCKLIST=<readable file with at least one term> (TONATIUH_LISTA_NEGRA also works): the site goes through the guardian first" >&2; exit 2; }
guardian=("$here/../guardian/guardian.sh" --blocklist "$TONATIUH_BLOCKLIST" --tree)
[ "${TONATIUH_TEST:-}" != 1 ] || [ -z "${TONATIUH_GUARDIAN:-}" ] || guardian=("$TONATIUH_GUARDIAN")
# the pages link to the repository (site.mjs): that exact URL, and only it, is taken out of the copy the guardian reads, as check.sh
# does for binaries; the owner's handle anywhere else is still red
[[ ${TONATIUH_REPO_URL:-} =~ ^https://[A-Za-z0-9.-]+(/[A-Za-z0-9._~-]+){2,}/$ ]] ||
  { echo "missing or malformed TONATIUH_REPO_URL (https://<host>/<owner>/<repository>/): the site was built with it" >&2; exit 2; }
# the site staged as docs-site/: the guardian's allowlist names docs-site/<version>/… (the v<version> folder) for its images and fonts (copies of docs/'s and the app's)
stage=$(mktemp -d); trap 'rm -rf "$stage"' EXIT; cp -a "$built" "$stage/docs-site"
python3 -I -c 'import os, sys
u = os.environb[b"TONATIUH_REPO_URL"]
for d, _, fs in os.walk(sys.argv[1]):
    for f in fs:
        p = os.path.join(d, f); b = open(p, "rb").read()
        if u in b: open(p, "wb").write(b.replace(u, b""))' "$stage"
"${guardian[@]}" "$stage" || { echo "the guardian found the above in the built site: nothing is published" >&2; exit 1; }

# from here a failure puts the checkout back as it was (it was clean), or the next run would refuse it
trap '[ $? = 0 ] || { git -C "$pages" reset -q --hard; git -C "$pages" clean -qfd; }; rm -rf "$stage"' EXIT
rm -rf "${pages:?}/v$v"; cp -a "$built/v$v" "$pages/v$v"
# the root index only ever points to the newest stable version: an rc, or an older version published later, leaves it as it is
newest=$(find "$pages" -mindepth 1 -maxdepth 1 -type d -name 'v*' -printf '%f\n' | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | sort -V | tail -n 1 || true)
[ "$newest" != "v$v" ] || cp "$built/index.html" "$pages/index.html"
touch "$pages/.nojekyll"   # the pages as they are, without GitHub's Jekyll
git -C "$pages" add -A
git -C "$pages" diff --cached --quiet && { echo "v$v in $pages is already this content: nothing new to commit"; exit 0; }
# the environment's GIT_AUTHOR_*/GIT_COMMITTER_* would win over -c and TZ (no hook on gh-pages catches them)
env -u GIT_AUTHOR_NAME -u GIT_AUTHOR_EMAIL -u GIT_AUTHOR_DATE -u GIT_COMMITTER_NAME -u GIT_COMMITTER_EMAIL -u GIT_COMMITTER_DATE TZ=UTC git -C "$pages" -c user.name=zylant -c user.email=zylant@casa-panel.local commit -q -m "Docs site $v"
echo "published v$v in $pages ($(git -C "$pages" rev-parse --short HEAD)); push it with: git -C $(printf %q "$pages") push <repository> gh-pages"
