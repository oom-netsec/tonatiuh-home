#!/bin/bash
# A tool in the cache is checked again on every use (audit 0.3): a changed or corrupt copy is never handed out; it is fetched again.
set -u
aqui=$(cd "$(dirname "$0")" && pwd); tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT; fallos=0
mkdir -p "$tmp/home/.cache/tonatiuh-producto/herramientas" "$tmp/bin"
printf '#!/bin/sh\necho "curl llamado" >>"%s/curl.log"; exit 22\n' "$tmp" >"$tmp/bin/curl"; chmod +x "$tmp/bin/curl"
d=$tmp/home/.cache/tonatiuh-producto/herramientas; v=$(sed -n 's/^ *shellcheck) *v=\([0-9.]*\);.*/\1/p' "$aqui/traer.sh")
printf '#!/bin/sh\necho buena\n' >"$d/shellcheck-$v"; chmod +x "$d/shellcheck-$v"; (cd "$d" && sha256sum "shellcheck-$v" >"shellcheck-$v.sha256")
s=$(HOME=$tmp/home PATH="$tmp/bin:$PATH" "$aqui/traer.sh" shellcheck 2>&1) && [ "$s" = "$d/shellcheck-$v" ] && [ ! -f "$tmp/curl.log" ] &&
  echo "  ✓ a cached copy that matches its sum is used without downloading" || { echo "  ✗ good cache: $s"; fallos=1; }
echo cambiada >>"$d/shellcheck-$v"
if s=$(HOME=$tmp/home PATH="$tmp/bin:$PATH" "$aqui/traer.sh" shellcheck 2>&1); then echo "  ✗ a changed cached copy was handed out: $s"; fallos=1
else grep -q 'curl llamado' "$tmp/curl.log" 2>/dev/null && echo "  ✓ a changed cached copy is not used: it is fetched again" || { echo "  ✗ changed cache: $s"; fallos=1; }; fi
rm -f "$d/shellcheck-$v.sha256" "$tmp/curl.log"; printf '#!/bin/sh\necho vieja\n' >"$d/shellcheck-$v"; chmod +x "$d/shellcheck-$v"
HOME=$tmp/home PATH="$tmp/bin:$PATH" "$aqui/traer.sh" shellcheck >/dev/null 2>&1 && { echo "  ✗ a cached copy without its sum was handed out"; fallos=1; } || echo "  ✓ a cached copy without its sum is fetched again"
exit "$fallos"
