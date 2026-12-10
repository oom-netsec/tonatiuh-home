#!/bin/bash
# Nothing from the laptop that built it goes into what is published: not its $HOME, its user, its host name, nor build paths
# (the tonatiuh-producto cache, the build temporaries). It looks everywhere: the content of each file, tars also raw (their
# headers carry uname and gname), the names of files and folders, the target of each link, and inside tar, gzip, xz, zstd,
# bzip2 and zip at any depth (the images go as tar → tar.gz → tar of layers).
# Fails closed: what it cannot read or open, and a compressed format it does not know, is red.
# Usage: clean.sh <folder or file>   Exits 0 if clean; otherwise says where (file!inside!the!tar).
# Only in the tests (with TONATIUH_TEST=1): TONATIUH_PRIVATE_TERMS="<terms>" instead of this laptop's.
# (TONATIUH_PRUEBA and TONATIUH_PRIVADOS, the old names, still work.)
set -uo pipefail
export LC_ALL=C
target=${1:?usage: clean.sh <folder or file>}
tmp=$(mktemp -d); trap 'chmod -R u+rwX "$tmp" 2>/dev/null; rm -rf "$tmp"' EXIT
test_mode=${TONATIUH_TEST:-${TONATIUH_PRUEBA:-}}; private_terms=${TONATIUH_PRIVATE_TERMS:-${TONATIUH_PRIVADOS:-}}
if [ "$test_mode" = 1 ] && [ -n "$private_terms" ]; then printf '%s\n' $private_terms >"$tmp/terms"
else
  { echo "$HOME"; id -un; h=$(hostname 2>/dev/null); case $h in '' | localhost*) ;; *) echo "$h"; echo "${h%%.*}" ;; esac; } | sort -u >"$tmp/terms"
fi
# the cache folder and build.sh's temporary folder (their names on disk)
printf '%s\n' ".cache/tonatiuh-producto" "/tmp/construir." >>"$tmp/terms"
dirty=0
red() { echo "  ✗ $1"; dirty=1; }
carries() { grep -qiF -f "$tmp/terms"; }   # reads standard input
# TONATIUH_REPO_URL: the public repository's URL, which build.sh links into the binaries (its owner's handle may be one of the
# terms). That exact string, case and all, is the one thing allowed to carry a term: it is cut out before looking, nothing else is
unrepo() { if [ -n "${TONATIUH_REPO_URL:-}" ]; then python3 -I -c 'import os, sys; sys.stdout.buffer.write(sys.stdin.buffer.read().replace(os.environb[b"TONATIUH_REPO_URL"], b""))'; else cat; fi; }
# file_carries <file>: 0 carries a term, 1 does not, 2 could not be read
file_carries() { local c; c=$(mktemp "$tmp/c.XXXXXX"); unrepo <"$1" >"$c" || { rm -f "$c"; return 2; }; grep -qaiF -f "$tmp/terms" "$c"; local e=$?; rm -f "$c"; return $e; }
# kind <file>: by its first bytes (not by the extension)
kind() {
  local m; m=$(od -An -tx1 -N6 "$1" 2>/dev/null | tr -d ' \n')
  case $m in
    1f8b*) echo gz ;; fd377a585a00) echo xz ;; 28b52ffd*) echo zst ;; 425a68*) echo bz2 ;; 504b0304* | 504b0506*) echo zip ;;
    377abcaf271c | 04224d18* | 5d00000* | 1f9d* | 1fa0* | 4c5a4950*) echo unknown ;;   # 7z, lz4, lzma, compress, lzip
    *) [ "$(od -An -c -j257 -N5 "$1" 2>/dev/null | tr -d ' ')" = ustar ] && echo tar || echo other ;;
  esac
}
# check <path> <name for the report> <depth>
check() {
  local f=$1 name=$2 n=$3 d t
  printf '%s\n' "${name##*!}" | carries && red "$name: the name carries something from the laptop"
  if [ -L "$f" ]; then readlink "$f" | carries && red "$name: the link target carries something from the laptop"; return; fi
  [ -f "$f" ] || return 0
  [ -r "$f" ] || { red "$name: cannot be read"; return; }
  t=$(kind "$f")
  case $t in
    gz | xz | zst | bz2 | zip | tar)
      [ "$n" -lt 12 ] || { red "$name: nested too deep to check"; return; }   # the real package reaches ~9 (each decompression counts)
      d=$(mktemp -d "$tmp/t.XXXXXX")
      case $t in
        gz) gzip -dc "$f" >"$d/x" ;; xz) xz -dc "$f" >"$d/x" ;; zst) zstd -qdc "$f" >"$d/x" ;; bz2) bzip2 -dc "$f" >"$d/x" ;;
        zip) unzip -qq "$f" -d "$d" ;; tar) file_carries "$f" && red "$name: the tar carries something from the laptop (content or headers)"
          tar -xf "$f" -C "$d" --no-same-owner ;;
      esac 2>/dev/null || { red "$name: could not be opened"; rm -rf "$d"; return; }
      chmod -R u+rwX "$d" 2>/dev/null   # what is inside gets read even if it comes without permissions (mode 000)
      if [ -f "$d/x" ]; then check "$d/x" "$name!(${t})" $((n + 1))
      else while IFS= read -r -d '' x; do check "$x" "$name!${x#"$d"/}" $((n + 1)); done < <(find "$d" -mindepth 1 -print0); fi
      rm -rf "$d" ;;
    unknown) red "$name: a compressed format it cannot open" ;;
    *) # named like a compressed file but it is not one: there is no telling what it is
      case $(printf '%s' "$f" | tr 'A-Z' 'a-z') in *.tar | *.tgz | *.gz | *.xz | *.zst | *.bz2 | *.zip) red "$name: could not be opened (it is not what its name says)"; return ;; esac
      file_carries "$f"; case $? in 0) red "$name: carries something from the laptop or a build path" ;; 1) ;; *) red "$name: could not be read" ;; esac ;;
  esac
}
if [ -d "$target" ]; then
  while IFS= read -r -d '' x; do check "$x" "${x#"$target"/}" 0; done < <(find "$target" -mindepth 1 -print0)
else check "$target" "$(basename "$target")" 0; fi
exit "$dirty"
