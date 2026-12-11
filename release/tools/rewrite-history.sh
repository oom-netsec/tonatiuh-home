#!/bin/bash
# The history rewrite before the first 0.4 push: the hooks refuse any commit the remote does not have whose dates are not +0000,
# and the offset is house data. This makes a NEW repository from SOURCE, with every author, committer and tagger date at the same
# instant in +0000; git filter-repo makes the hashes cited in commit messages follow, and a last commit on each rewritten branch
# makes the hashes cited in its files follow (full or abbreviated, whole words of 7 to 40 hex that name a rewritten commit).
# Trees are not changed. SOURCE is only read; nothing is pushed; OUT has no remote. The old → new map is OUT/hash-map.txt.
#   rewrite-history.sh SOURCE OUT [REVS...]     REVS: what to rewrite, as for git rev-list (default: everything), e.g.
#                                               origin/main..release-0.4 to leave what is already public as it is
set -euo pipefail
[ $# -ge 2 ] || { echo "usage: $0 SOURCE OUT [REVS...]" >&2; exit 2; }
src=$1 out=$2; shift 2
[ ! -e "$out" ] || { echo "$out already exists: the rewrite always starts from a fresh clone" >&2; exit 1; }
git filter-repo --version >/dev/null 2>&1 || { echo "git filter-repo is needed (dnf/apt install git-filter-repo)" >&2; exit 1; }
git clone -q --mirror --no-local "$src" "$out"
cd "$out"
git config core.hooksPath /dev/null   # a bare scratch copy: the hooks run where it is pushed from
# only branches, tags and the remote-tracking refs REVS may name: private refs (old backups) are not part of what is published
git for-each-ref --format="%(refname)" | grep -Ev "^refs/(heads|tags|remotes)/" | while read -r r; do git update-ref -d "$r"; done
utc='
for a in ("author_date", "committer_date"):
    when = getattr(commit, a)
    setattr(commit, a, when.split(b" ")[0] + b" +0000")
'
tag='
if tag.tagger_date:
    tag.tagger_date = tag.tagger_date.split(b" ")[0] + b" +0000"
'
refs=(); [ $# -eq 0 ] || refs=(--refs "$@")
git filter-repo --force --quiet "${refs[@]}" --commit-callback "$utc" --tag-callback "$tag"
map=filter-repo/commit-map
[ -s "$map" ] || { echo "filter-repo left no commit map" >&2; exit 1; }
awk 'NR > 1 && $1 != $2' "$map" >hash-map.txt
git remote | while read -r r; do git remote remove "$r"; done
# the source's remote-tracking refs (REVS may name them, e.g. origin/main) go once the rewrite is done: OUT pushes nothing by itself
git for-each-ref --format='%(refname)' refs/remotes | while read -r r; do git update-ref -d "$r"; done

# the files at each rewritten branch tip
python3 -I - <<'EOF'
import os, re, subprocess as sp, time
def git(*a, inp=None, env=None):
    return sp.run(("git",) + a, input=inp, capture_output=True, check=True, env=env).stdout
old = {}
for line in open("hash-map.txt"):
    o, n = line.split()
    old[o] = n
new = set(old.values())
def follow(h):
    hits = [o for o in old if o.startswith(h)] if len(h) < 40 else ([h] if h in old else [])
    return old[hits[0]][: len(h)] if len(hits) == 1 else h
hexword = re.compile(rb"(?<![0-9a-fA-F])[0-9a-f]{7,40}(?![0-9a-fA-F])")
def fix(data):
    return hexword.sub(lambda m: follow(m.group(0).decode()).encode(), data)
now = str(int(time.time())) + " +0000"
for ref in git("for-each-ref", "--format=%(refname)", "refs/heads").decode().split():
    tip = git("rev-parse", ref).decode().strip()
    if tip not in new:
        continue
    idx = os.path.abspath("filter-repo/index")
    env = dict(os.environ, GIT_INDEX_FILE=idx)
    git("read-tree", tip, env=env)
    changed = []
    for row in git("ls-tree", "-r", "-z", tip).split(b"\0"):
        if not row:
            continue
        meta, path = row.split(b"\t", 1)
        mode, kind, blob = meta.split()
        if kind != b"blob" or mode == b"160000":
            continue
        data = git("cat-file", "blob", blob.decode())
        if b"\0" in data[:8000]:
            continue
        fixed = fix(data)
        if fixed != data:
            nb = git("hash-object", "-w", "--stdin", inp=fixed).decode().strip()
            git("update-index", "--cacheinfo", mode.decode() + "," + nb + "," + path.decode(), env=env)
            changed.append(path.decode())
    tree = git("write-tree", env=env).decode().strip()
    os.remove(idx)
    if not changed:
        continue
    who = dict(os.environ, GIT_AUTHOR_DATE=now, GIT_COMMITTER_DATE=now)
    for k, v in (("NAME", "%an"), ("EMAIL", "%ae")):
        who["GIT_AUTHOR_" + k] = who["GIT_COMMITTER_" + k] = git("show", "-s", "--format=" + v, tip).decode().strip()
    msg = "History rewrite: the commit hashes cited in " + ", ".join(sorted(changed)) + " follow the new history (dates in +0000)\n"
    c = git("commit-tree", tree, "-p", tip, inp=msg.encode(), env=who).decode().strip()
    git("update-ref", ref, c, tip)
    print(ref, "->", c[:12], "updates", len(changed), "file(s)")
EOF
