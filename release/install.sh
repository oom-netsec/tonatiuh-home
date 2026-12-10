#!/bin/sh
# Installs Tonatiuh on this machine from the package this script is in. It first shows the plan and asks to confirm.
# Usage: sudo ./install.sh [--require-signature] [--key <tonatiuh-release.pub>] [--plan] [--yes] [more options: ./tonatiuh install --help]
# (--exigir-firma and --llave, their 0.3 names, keep working until 1.0)
# Before anything: every file of the package against its SHA256SUMS and, if the release signature (tonatiuh-<v>.tar.gz.sig) is next
# to the package's tar.gz, that signature with the release public key: tonatiuh-release.pub next to the package (a Release asset, and
# in the repository; never inside the package) or --key. Without a signature or a key it warns and goes on; --require-signature stops.
set -eu
AQUI=$(cd "$(dirname "$0")" && pwd)
case "${LC_ALL:-${LC_MESSAGES:-${LANG:-}}}" in es*) ES=1 ;; *) ES= ;; esac
t() { if [ -n "$ES" ]; then printf '%s\n' "$1"; else printf '%s\n' "$2"; fi; }
exigir=0 llave=
# --require-signature and --key are ours: they are not passed along
n=$#; i=0
while [ "$i" -lt "$n" ]; do
  a=$1; shift; i=$((i + 1))
  case $a in
    --require-signature | --exigir-firma) exigir=1 ;;
    --key | --llave) [ "$i" -lt "$n" ] || { t "tonatiuh: $a necesita la ruta de tonatiuh-release.pub" "tonatiuh: $a needs the path of tonatiuh-release.pub" >&2; exit 2; }
      llave=$1; shift; i=$((i + 1)) ;;
    *) set -- "$@" "$a" ;;
  esac
done
(cd "$AQUI" && sha256sum -c SHA256SUMS >/dev/null 2>&1) || {
  t "tonatiuh: el paquete no coincide con su SHA256SUMS (un archivo cambió o falta): no se instala. Vuelve a bajarlo." \
    "tonatiuh: the package does not match its SHA256SUMS (a file changed or is missing): not installing. Download it again." >&2; exit 1; }
v=$(sed -n 's/^version=//p' "$AQUI/version.txt")
paq=$(dirname "$AQUI")/tonatiuh-$v.tar.gz pub=${llave:-$(dirname "$AQUI")/tonatiuh-release.pub}
if [ -f "$paq.sig" ] && [ -f "$paq" ] && [ -f "$pub" ] && command -v ssh-keygen >/dev/null 2>&1; then
  firmantes=$(mktemp)
  printf 'tonatiuh-release namespaces="tonatiuh-release" %s\n' "$(cut -d' ' -f1,2 "$pub")" >"$firmantes"
  ok=0; ssh-keygen -q -Y verify -f "$firmantes" -I tonatiuh-release -n tonatiuh-release -s "$paq.sig" <"$paq" >/dev/null 2>&1 && ok=1
  rm -f "$firmantes"
  [ "$ok" = 1 ] || {
    t "tonatiuh: la firma de $paq NO es válida: no se instala." "tonatiuh: the signature of $paq is NOT valid: not installing." >&2; exit 1; }
  # the folder is what was signed: its SHA256SUMS is the one inside the signed tar.gz
  [ "$(tar -xzOf "$paq" "$v/SHA256SUMS" 2>/dev/null | sha256sum)" = "$(sha256sum <"$AQUI/SHA256SUMS")" ] || {
    t "tonatiuh: esta carpeta no es la del paquete firmado: no se instala." "tonatiuh: this folder is not the signed package's: not installing." >&2; exit 1; }
  t "Firma OK ($paq.sig, tonatiuh-release)." "Good signature ($paq.sig, tonatiuh-release)."
elif [ "$exigir" = 1 ]; then
  falta=; for f in "$paq.sig" "$paq" "$pub"; do [ -f "$f" ] || falta="$falta $f"; done
  command -v ssh-keygen >/dev/null 2>&1 || falta="$falta ssh-keygen"
  t "tonatiuh: --require-signature, y no se puede comprobar la firma; falta:$falta. No se instala." \
    "tonatiuh: --require-signature, and the signature cannot be checked; missing:$falta. Not installing." >&2; exit 1
else
  t "Aviso: no se comprobó la firma (hace falta $paq.sig y tonatiuh-release.pub junto al paquete, o --key): solo el SHA-256. El manual dice cómo verificarla a mano." \
    "Warning: the signature was not checked (it needs $paq.sig and tonatiuh-release.pub next to the package, or --key): only the SHA-256. The manual says how to verify it by hand." >&2
fi
exec sh "$AQUI/tonatiuh" install "$@"
