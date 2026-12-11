#!/bin/bash
# The history rewrite before the first 0.4 push: every author, committer and tagger date keeps its instant and gets +0000; the
# hashes cited in commit messages and in the files at each rewritten tip follow the new history; the trees are unchanged; the
# source repository is never touched (the script works on its own clone, and pushes nothing). Made-up history, in a temporary folder.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
failures=0; ok() { echo "  ✓ $1"; }; fail() { echo "  ✗ $1"; failures=$((failures + 1)); }
echo "history rewrite"
S=$tmp/src; git init -q -b main "$S"; cd "$S" || exit 1
g() { git -c user.name=t -c user.email=t@example.invalid -c core.hooksPath=/dev/null "$@"; }
at() { GIT_AUTHOR_DATE="$1" GIT_COMMITTER_DATE="$1" g commit -q --allow-empty -m "$2"; }
echo a >f; git add f; at '2026-01-01T10:00:00+0530' 'first'
first=$(git rev-parse HEAD)
GIT_COMMITTER_DATE='2026-01-01T11:00:00+0530' g tag -a v1 -m 'v1'
echo b >f; git add f; at '2026-01-02T10:00:00+0000' "second, after ${first:0:7}"
git checkout -q -b topic
printf 'pinned %s\nshort %s\nsum %s\n' "$first" "${first:0:9}" "$(printf x | sha256sum | cut -c1-64)" >cites.txt
mkdir -p release/guardian; printf 'baseline %s\n' "$first" >release/guardian/allowlist-baseline
git add cites.txt release/guardian; at '2026-01-03T10:00:00+0530' 'third cites in a file'
git checkout -q main; GIT_AUTHOR_DATE='2026-01-04T10:00:00+0530' GIT_COMMITTER_DATE='2026-01-04T10:00:00+0530' g merge -q --no-ff -m 'merge topic' topic
git update-ref refs/stray/x HEAD~1   # a private ref (an old backup): not part of what is published
before=$(git for-each-ref --format='%(refname) %(objectname)' | sort)
tree=$(git rev-parse 'main^{tree}'); stamps=$(git log --format='%at %ct' main)

O=$tmp/out
"$R/release/tools/rewrite-history.sh" "$S" "$O" >"$tmp/log" 2>&1 || { fail "the rewrite failed"; tail -5 "$tmp/log"; }
[ "$(cd "$S" && git for-each-ref --format='%(refname) %(objectname)' | sort)" = "$before" ] && ok "the source repository is untouched" || fail "the source changed"
cd "$O" 2>/dev/null || { fail "no output repository"; echo "failures: $failures"; exit 1; }
off=$(git log --all --format='%ad%n%cd' --date=format:%z | sort -u)
[ "$off" = "+0000" ] && ok "every author and committer date is +0000" || fail "offsets left: $off"
tg=$(git for-each-ref --format='%(taggerdate:format:%z)' refs/tags/v1)
[ "$tg" = "+0000" ] && ok "the tag's tagger date is +0000" || fail "tagger offset: $tg"
[ "$(git cat-file -p v1 | sed -n 's/^tagger .* \([0-9]*\) [-+][0-9]*$/\1/p')" = "$(cd "$S" && git cat-file -p v1 | sed -n 's/^tagger .* \([0-9]*\) [-+][0-9]*$/\1/p')" ] &&
  ok "the tagger instant is kept" || fail "the tagger instant changed"
# the newest commit is the one that updates cited hashes; everything under it is the old history, instant by instant
top=$(git log -1 --format=%s main)
case $top in "History rewrite:"*) base=main^ ;; *) base=main ;; esac
[ "$(git log --format='%at %ct' "$base")" = "$stamps" ] && ok "every instant is kept" || fail "instants changed"
[ "$(git rev-parse "$base^{tree}")" = "$tree" ] && ok "the old tip's tree is unchanged" || fail "the tree changed"
nfirst=$(git rev-list --max-parents=0 main)
[ "$nfirst" != "$first" ] && ok "the hashes are new" || fail "the first commit kept its hash"
git log --format=%s main | grep -qx "second, after ${nfirst:0:7}" && ok "a hash cited in a message follows" || fail "message: $(git log --format=%s main | grep second)"
c=$(git show main:cites.txt)
grep -qx "pinned $nfirst" <<<"$c" && grep -qx "short ${nfirst:0:9}" <<<"$c" && ok "full and short hashes cited in a file follow" || fail "file: $c"
grep -qx "sum $(printf x | sha256sum | cut -c1-64)" <<<"$c" && ok "a checksum is left alone" || fail "the checksum changed"
[ -s "$O/hash-map.txt" ] && grep -q "^$first $nfirst$" "$O/hash-map.txt" && ok "the map old → new is written" || fail "no hash map"
[ -z "$(git for-each-ref refs/stray)" ] && ok "only branches and tags are carried over" || fail "a private ref came along"
[ -z "$(git remote)" ] && ok "the output has no remote (nothing can be pushed by mistake)" || fail "remotes: $(git remote)"
[ "$(git show -s --format="%an %ae" "$base")" = "$(cd "$S" && git show -s --format="%an %ae" main)" ] && ok "authorship as it was" || fail "authorship changed"

git log -1 --format=%B main | grep -q '^Allowlist-change: ' && ok "updating the guardian's pinned hashes says why (Allowlist-change)" || fail "no Allowlist-change line: $(git log -1 --format=%B main)"
# a range: only what the remote does not have is rewritten; main stays as it is
O2=$tmp/out2
"$R/release/tools/rewrite-history.sh" "$S" "$O2" main~1..topic >"$tmp/log2" 2>&1 || { fail "the range rewrite failed"; tail -5 "$tmp/log2"; }
cd "$O2" 2>/dev/null && {
  [ "$(git rev-parse main)" = "$(cd "$S" && git rev-parse main)" ] && ok "a range leaves main alone" || fail "main changed in a range rewrite"
  [ "$(git log -1 --format=%cd --date=format:%z topic)" = "+0000" ] && ok "a range rewrites its commits" || fail "the range kept its offset"
}
"$R/release/tools/rewrite-history.sh" "$S" "$O" >/dev/null 2>&1 && fail "it wrote over an existing folder" || ok "it refuses an existing output folder"

# scrubbing, from a list that lives outside the repo: a blob replaced with the next commit's version, blocklist terms replaced in a
# file and in a message (the terms come from the blocklist file, never from the script), a text dropped from a message
P=$tmp/scrub-src; git init -q -b main "$P"; cd "$P" || exit 1
echo 'clean' >gen.go; echo 'x' >imp.go; git add .; at '2026-02-01T10:00:00+0000' 'start'
echo 'chance hit AAAA' >gen.go; printf 'host := "Zorro  Azul"\nzorro_azul\n' >imp.go; git add .; at '2026-02-02T10:00:00+0000' 'import'
bad=$(git rev-parse HEAD)
echo 'regenerated' >gen.go; git add .; at '2026-02-03T10:00:00+0000' 'regenerate'
at '2026-02-04T10:00:00+0000' 'sweep: nothing of ZorroAzul left'; msg=$(git rev-parse HEAD)
at '2026-02-05T10:00:00+0000' 'test: the zone is the fixed one (UTC-9, Etc/GMT+9)'; zone=$(git rev-parse HEAD)
printf 'zorro azul\n' >"$tmp/blocklist"
printf '# made-up\nblob-next %s gen.go\nblob-terms %s imp.go\nmsg-terms %s\nmsg-drop %s UTC-9, Etc/GMT+9\n' "${bad:0:7}" "${bad:0:7}" "${msg:0:7}" "$zone" >"$tmp/scrub"
O3=$tmp/out3
"$R/release/tools/rewrite-history.sh" --blocklist "$tmp/blocklist" --scrub "$tmp/scrub" "$P" "$O3" >"$tmp/log3" 2>&1 || { fail "the scrubbing rewrite failed"; tail -5 "$tmp/log3"; }
cd "$O3" 2>/dev/null && {
  nb=$(git rev-parse main~3)
  [ "$(git show "$nb:gen.go")" = regenerated ] && ok "a blob is replaced with the next commit's version" || fail "gen.go: $(git show "$nb:gen.go")"
  git log -p --all --format=%B | grep -qiE 'zorro[^a-z]*azul' && fail "a blocklist term is left in the new history" || ok "no blocklist term left, in files or messages"
  [ "$(git show "$nb:imp.go" | wc -l)" = 2 ] && ok "the rest of the file stays" || fail "imp.go: lines changed"
  git log -1 --format=%s main | grep -qx 'test: the zone is the fixed one' && ok "a text is dropped from a message" || fail "message: $(git log -1 --format=%s main)"
  git log --format=%s main | grep -qx 'regenerate' && ok "other messages stay" || fail "another message changed"
  grep -q 'zorro\|Zorro' "$tmp/log3" && fail "the log shows a term" || ok "the log never shows a term"
}
cd "$tmp" && printf 'blob-next deadbee gen.go\n' >"$tmp/scrub2"
"$R/release/tools/rewrite-history.sh" --scrub "$tmp/scrub2" "$P" "$tmp/out4" >/dev/null 2>&1 && fail "a scrub line naming no commit passed" || ok "a scrub line naming no commit stops the rewrite"
"$R/release/tools/rewrite-history.sh" --check main "$P" "$tmp/out5" >/dev/null 2>&1 && fail "--check ran without a blocklist" || ok "--check needs the blocklist"
# --main BRANCH: OUT keeps only main (that branch's rewritten tip) and the release tags (v*), ready to push
cd "$S" && git tag scratch-tag HEAD~1 2>/dev/null; git branch -q extra main~1 2>/dev/null
"$R/release/tools/rewrite-history.sh" --main topic "$S" "$tmp/out6" >/dev/null 2>&1 || fail "--main failed"
cd "$tmp/out6" 2>/dev/null && {
  [ "$(git for-each-ref --format='%(refname)' | sort | tr '\n' ' ')" = "refs/heads/main refs/tags/v1 " ] && ok "--main: only main and the release tags" || fail "refs: $(git for-each-ref --format='%(refname)' | tr '\n' ' ')"
  [ "$(git rev-parse 'main^{tree}')" = "$(cd "$S" && git rev-parse 'topic^{tree}')" ] || [ "$(git log -1 --format=%s main | cut -c1-16)" = "History rewrite:" ] && ok "--main: main is the branch's tree" || fail "main's tree"
  [ "$(git symbolic-ref HEAD)" = refs/heads/main ] && ok "--main: HEAD is main" || fail "HEAD: $(git symbolic-ref HEAD)"
}
echo "failures: $failures"; [ "$failures" = 0 ]
