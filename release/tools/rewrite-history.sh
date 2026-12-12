#!/bin/bash
# The history rewrite before the first 0.4 push: the hooks refuse any commit the remote does not have whose dates are not +0000,
# and the offset is house data. This makes a NEW repository from SOURCE, with every author, committer and tagger date at the same
# instant in +0000; git filter-repo makes the hashes cited in commit messages follow, and a last commit on each rewritten branch
# makes the hashes cited in its files follow (full or abbreviated, whole words of 7 to 40 hex that name a rewritten commit).
# Trees are not changed. SOURCE is only read; nothing is pushed; OUT has no remote. The old → new map is OUT/hash-map.txt.
#   rewrite-history.sh [--blocklist FILE] [--scrub FILE] SOURCE OUT [REVS...]
#     REVS: what to rewrite, as for git rev-list (default: everything), e.g. origin/main..release-0.4 to leave what is public as it is.
#     --scrub FILE: what else to clean, one per line (# comments); it lives outside the repo, since it may name house data:
#        blob-next <commit> <path>    that file's content at <commit> becomes the next differing version on the way to the tips
#        blob-terms <commit> <path>   the blocklist terms in that file's content at <commit> become «redacted»
#        msg-terms <commit>           the blocklist terms in that commit's message become «redacted»
#        msg-drop <commit> <text>     <text> (and the brackets left around it) goes from that commit's message
#     A blob is replaced wherever the same content appears. The terms come only from --blocklist, read where the callbacks run; they
#     are never copied or printed.
#     --main BRANCH: OUT keeps only main, at BRANCH's rewritten tip, and the release tags (v*): what gets pushed, nothing else.
#     --check RANGE (repeatable, names as in OUT, e.g. 635e95c..integracion-0.4 or main): after the rewrite, the guardian of RANGE's
#     tip, with --blocklist (gitleaks included), judges RANGE; any finding fails the run.
set -euo pipefail
usage() { echo "usage: $0 [--blocklist FILE] [--scrub FILE] SOURCE OUT [REVS...]" >&2; exit 2; }
blocklist='' scrub='' checks=() main=''
while [ $# -gt 0 ]; do case $1 in
  --blocklist) blocklist=${2:-}; shift 2 || usage ;;
  --scrub) scrub=${2:-}; shift 2 || usage ;;
  --check) checks+=("${2:-}"); shift 2 || usage ;;
  --main) main=${2:-}; shift 2 || usage ;;
  --*) usage ;;
  *) break ;;
esac; done
[ $# -ge 2 ] || usage
src=$1 out=$2; shift 2
[ -z "$blocklist" ] || [ -r "$blocklist" ] || { echo "cannot read the blocklist" >&2; exit 2; }
[ -z "$scrub" ] || [ -r "$scrub" ] || { echo "cannot read $scrub" >&2; exit 2; }
[ ${#checks[@]} -eq 0 ] || [ -n "$blocklist" ] || { echo "--check needs --blocklist" >&2; exit 2; }
[ -z "$scrub" ] || [ -n "$blocklist" ] || ! grep -qE '^(blob|msg)-terms ' "$scrub" || { echo "*-terms lines need --blocklist" >&2; exit 2; }
blocklist=${blocklist:+$(realpath "$blocklist")}; scrub=${scrub:+$(realpath "$scrub")}
[ ! -e "$out" ] || { echo "$out already exists: the rewrite always starts from a fresh clone" >&2; exit 1; }
git filter-repo --version >/dev/null 2>&1 || { echo "git filter-repo is needed (dnf/apt install git-filter-repo)" >&2; exit 1; }
git clone -q --mirror --no-local "$src" "$out"
cd "$out"
git config core.hooksPath /dev/null   # a bare scratch copy: the hooks run where it is pushed from
# only branches, tags and the remote-tracking refs REVS may name: private refs (old backups) are not part of what is published
git for-each-ref --format="%(refname)" | { grep -Ev "^refs/(heads|tags|remotes)/" || true; } | while read -r r; do git update-ref -d "$r"; done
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
work=$(mktemp -d); trap 'rm -rf "$work"' EXIT
# the scrub list resolved against the clone: full commit ids, blob ids, and each blob-next's replacement content
python3 -I - "$scrub" "$work" "$@" <<'EOF'
import json, subprocess as sp, sys
scrub, work, revs = sys.argv[1], sys.argv[2], sys.argv[3:]
def git(*a):
    r = sp.run(("git",) + a, capture_output=True)
    return r.stdout.decode().strip() if r.returncode == 0 else None
inrange = set(git("rev-list", *(revs or ["--all"])).split())
plan = {"blob_next": {}, "blob_terms": [], "msg_terms": [], "msg_drop": {}}
for n, line in enumerate(open(scrub) if scrub else [], 1):
    line = line.rstrip("\n")
    if not line.strip() or line.lstrip().startswith("#"):
        continue
    kind, _, rest = line.partition(" ")
    ref, _, arg = rest.partition(" ")
    c = git("rev-parse", "--verify", "-q", ref + "^{commit}")
    if not c:
        sys.exit(f"scrub line {n}: {ref} names no commit")
    if c not in inrange:
        print(f"scrub line {n}: {ref[:12]} is not in what is rewritten: left as it is")
        continue
    if kind in ("blob-next", "blob-terms"):
        b = git("rev-parse", "--verify", "-q", f"{c}:{arg}")
        if not b:
            sys.exit(f"scrub line {n}: no {arg} at {ref}")
        if kind == "blob-terms":
            plan["blob_terms"].append(b)
            continue
        later = git("rev-list", "--reverse", "--ancestry-path", f"{c}..", "--all", "--", arg) or ""
        nxt = next((x for x in (git("rev-parse", "-q", "--verify", f"{l}:{arg}") for l in later.split()) if x and x != b), None)
        if not nxt:
            sys.exit(f"scrub line {n}: {arg} never changes after {ref}")
        plan["blob_next"][b] = nxt
        print(f"scrub line {n}: {arg} at {ref[:12]} takes the next version ({nxt[:12]})")
    elif kind == "msg-terms":
        plan["msg_terms"].append(c)
    elif kind == "msg-drop" and arg:
        plan["msg_drop"].setdefault(c, []).append(arg)
    else:
        sys.exit(f"scrub line {n}: unknown «{kind}»")
json.dump(plan, open(work + "/plan.json", "w"))
EOF
# the callbacks: dates in +0000 on everything, and the scrubbing; the blocklist is read here and stays in memory
common='
import json, os, re, subprocess
g = globals()
if "PLAN" not in g:
    g["PLAN"] = json.load(open(os.environ["RW_PLAN"]))
    terms = []
    if os.environ.get("RW_BLOCKLIST"):
        for l in open(os.environ["RW_BLOCKLIST"], encoding="utf-8"):
            l = l.strip()
            if l and not l.startswith("#"):
                terms.append(re.compile(r"[\s_.-]*".join(re.escape(w) for w in l.split()).encode(), re.I))
    g["TERMS"] = terms
    g["redact"] = lambda d: [d := t.sub(b"redacted", d) for t in g["TERMS"]] and d or d
'
utc="$common"'
for a in ("author_date", "committer_date"):
    when = getattr(commit, a)
    setattr(commit, a, when.split(b" ")[0] + b" +0000")
oid = commit.original_id.decode() if commit.original_id else ""
if oid in PLAN["msg_terms"]:
    commit.message = redact(commit.message)
for t in PLAN["msg_drop"].get(oid, []):
    m = commit.message.replace(t.encode(), b"").replace(b" ()", b"").replace(b"()", b"")
    commit.message = re.sub(rb"[ \t]+(\n|$)", rb"\1", m)
'
blob="$common"'
oid = blob.original_id.decode() if blob.original_id else ""
if oid in PLAN["blob_next"]:
    blob.data = subprocess.run(["git", "cat-file", "blob", PLAN["blob_next"][oid]], capture_output=True, check=True).stdout
elif oid in PLAN["blob_terms"]:
    blob.data = redact(blob.data)
'
RW_PLAN=$work/plan.json RW_BLOCKLIST=$blocklist git filter-repo --force --quiet --prune-empty never --prune-degenerate never "${refs[@]}" --commit-callback "$utc" --tag-callback "$tag" --blob-callback "$blob"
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
    if any(p.startswith("release/guardian/allowlist") for p in changed):   # the guardian asks why its lists change
        msg += "\nAllowlist-change: the pinned commit hashes follow the rewritten history\n"
    c = git("commit-tree", tree, "-p", tip, inp=msg.encode(), env=who).decode().strip()
    git("update-ref", ref, c, tip)
    print(ref, "->", c[:12], "updates", len(changed), "file(s)")
EOF

if [ -n "$main" ]; then   # what gets pushed: main at that branch's rewritten tip, the release tags, nothing else
  tip=$(git rev-parse --verify -q "refs/heads/$main^{commit}") || { echo "--main $main: no such branch" >&2; exit 1; }
  git for-each-ref --format='%(refname)' refs/heads | while read -r r; do git update-ref -d "$r"; done
  git update-ref refs/heads/main "$tip"; git symbolic-ref HEAD refs/heads/main
  git for-each-ref --format='%(refname)' refs/tags | { grep -v '^refs/tags/v[0-9]' || true; } | while read -r r; do git update-ref -d "$r"; done
  git reflog expire --expire=now --all; git gc -q --prune=now
fi

# the check: every author, committer and tagger date in +0000, and the guardian of each RANGE's tip over RANGE
# (what was rewritten: the new commits of the map, and the annotated tags on them)
# (with --main, what is no longer reachable was pruned: only the commits still here)
kept=$(cut -d' ' -f2 hash-map.txt | git cat-file --batch-check='%(objectname) %(objecttype)' | awk '$2 == "commit" { print $1 }')
bad=$(printf '%s\n' "$kept" | { grep . || true; } | git log --no-walk --stdin --format='%ad%n%cd' --date=format:%z | sort -u | grep -vx '+0000' || true)
bad=$bad$(git for-each-ref --format='%(*objectname) %(taggerdate:format:%z)' refs/tags | grep -Ff <(printf '%s\n' "$kept") | grep -v ' +0000$' || true)
[ -z "$bad" ] || { echo "offsets left after the rewrite: $bad" >&2; exit 1; }
for r in "${checks[@]}"; do
  tip=$(git rev-parse --verify -q "${r##*..}^{commit}") || { echo "--check $r: no such tip" >&2; exit 1; }
  a=; [[ $r != *..* ]] || a=$(git rev-parse --verify -q "${r%%..*}^{commit}") || { echo "--check $r: no such start" >&2; exit 1; }
  rm -rf "$work/chk"; git clone -q --no-local --no-checkout "$PWD" "$work/chk"; git -C "$work/chk" checkout -q --detach "$tip"
  if (cd "$work/chk" && TONATIUH_BLOCKLIST="$blocklist" release/guardian/guardian.sh --blocklist "$blocklist" --range "${a:+$a..}$tip"); then
    echo "check $r: the guardian with the blocklist (and gitleaks) found nothing"
  else echo "check $r: the guardian found the above" >&2; exit 1; fi
done
