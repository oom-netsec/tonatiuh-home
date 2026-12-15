#!/bin/sh
# Installs Tonatiuh on this machine from the package this script is in. It first shows the plan and asks to confirm.
# Usage: sudo ./install.sh [--require-signature] [--key <tonatiuh-release.pub>] [--plan] [--yes] [more options: ./tonatiuh install --help]
# (--exigir-firma and --llave, their 0.3 names, keep working until 1.0)
# Before anything: every file of the package against its SHA256SUMS and, if the release signature (tonatiuh-<v>.tar.gz.sig) is next
# to the package's tar.gz, that signature with the release public key pinned below (release/signing/tonatiuh-release.pub; this
# script is inside the package, under its SHA256SUMS), or with --key <path> on purpose; it shows the key's fingerprint, to compare
# with the one in the manual. A key that merely sits next to the package is not trusted. Without a signature it warns and goes on;
# --require-signature stops.
set -eu
PINNED_KEY='ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIPcC9VGDbcDc56cwoKEYc+hw3pN0Fos4GdXtSNCPB4yH'
HERE=$(cd "$(dirname "$0")" && pwd -P)   # the real folder: the signature is next to it, not next to a link (verification 0.5b XT3)
case "${LC_ALL:-${LC_MESSAGES:-${LANG:-}}}" in es*) ES=1 ;; *) ES= ;; esac
t() { if [ -n "$ES" ]; then printf '%s\n' "$1"; else printf '%s\n' "$2"; fi; }
require=0 key=
# --require-signature and --key are ours: they are not passed along
n=$#; i=0
while [ "$i" -lt "$n" ]; do
  a=$1; shift; i=$((i + 1))
  case $a in
    --require-signature | --exigir-firma) require=1 ;;
    --key | --llave) [ "$i" -lt "$n" ] || { t "tonatiuh: $a necesita la ruta de tonatiuh-release.pub" "tonatiuh: $a needs the path of tonatiuh-release.pub" >&2; exit 2; }
      key=$1; shift; i=$((i + 1)) ;;
    *) set -- "$@" "$a" ;;
  esac
done
# a --key that names no file is a mistake, never a quiet way past the signature (verification 0.5 VT8)
[ -z "$key" ] || [ -f "$key" ] || { t "tonatiuh: --key $key no es un archivo: no se instala." "tonatiuh: --key $key is not a file: not installing." >&2; exit 1; }
(cd "$HERE" && sha256sum -c SHA256SUMS >/dev/null 2>&1) || {
  t "tonatiuh: el paquete no coincide con su SHA256SUMS (un archivo cambió o falta): no se instala. Vuelve a bajarlo." \
    "tonatiuh: the package does not match its SHA256SUMS (a file changed or is missing): not installing. Download it again." >&2; exit 1; }
v=$(sed -n 's/^version=//p' "$HERE/version.txt")
pkg=$(dirname "$HERE")/tonatiuh-$v.tar.gz
if [ -f "$pkg.sig" ] && [ -f "$pkg" ] && { [ -z "$key" ] || [ -f "$key" ]; } && command -v ssh-keygen >/dev/null 2>&1; then
  # the key's type and base64 from its first line that is not a comment, whatever the spacing or line ends (audit 0.5 T7)
  pub=$PINNED_KEY; [ -z "$key" ] || pub=$(tr -d '\r' <"$key" | awk '$1 != "" && $1 !~ /^#/ { print $1, $2; exit }')
  fpr=$(printf '%s\n' "$pub" | ssh-keygen -lf - 2>/dev/null | cut -d' ' -f2)
  signers=$(mktemp)
  printf 'tonatiuh-release namespaces="tonatiuh-release" %s\n' "$pub" >"$signers"
  ok=0; ssh-keygen -q -Y verify -f "$signers" -I tonatiuh-release -n tonatiuh-release -s "$pkg.sig" <"$pkg" >/dev/null 2>&1 && ok=1
  rm -f "$signers"
  [ "$ok" = 1 ] || {
    t "tonatiuh: la firma de $pkg NO es válida: no se instala." "tonatiuh: the signature of $pkg is NOT valid: not installing." >&2; exit 1; }
  # the folder is what was signed: its SHA256SUMS is the one inside the signed tar.gz
  [ "$(tar -xzOf "$pkg" "$v/SHA256SUMS" 2>/dev/null | sha256sum)" = "$(sha256sum <"$HERE/SHA256SUMS")" ] || {
    t "tonatiuh: esta carpeta no es la del paquete firmado: no se instala." "tonatiuh: this folder is not the signed package's: not installing." >&2; exit 1; }
  t "Firma OK ($pkg.sig, tonatiuh-release, llave $fpr)." "Good signature ($pkg.sig, tonatiuh-release, key $fpr)."
  # --key is for a fork that signs with its own key: never quietly in place of the release key
  if [ "$pub" != "$PINNED_KEY" ]; then
    pfpr=$(printf '%s\n' "$PINNED_KEY" | ssh-keygen -lf - 2>/dev/null | cut -d' ' -f2)
    t "AVISO: la llave de --key ($fpr) no es la llave de las versiones de Tonatiuh ($pfpr): este paquete lo firmó otra llave, no el proyecto." \
      "WARNING: the --key key ($fpr) is not the release key of Tonatiuh ($pfpr): this package was signed by another key, not by the project." >&2
  fi
elif [ "$require" = 1 ]; then
  missing=; for f in "$pkg.sig" "$pkg" ${key:+"$key"}; do [ -f "$f" ] || missing="$missing $f"; done
  command -v ssh-keygen >/dev/null 2>&1 || missing="$missing ssh-keygen"
  t "tonatiuh: --require-signature, y no se puede comprobar la firma; falta:$missing. No se instala." \
    "tonatiuh: --require-signature, and the signature cannot be checked; missing:$missing. Not installing." >&2; exit 1
else
  t "Aviso: no se comprobó la firma (hace falta $pkg.sig junto al paquete${key:+, y $key}): solo el SHA-256. El manual dice cómo verificarla a mano." \
    "Warning: the signature was not checked (it needs $pkg.sig next to the package${key:+, and $key}): only the SHA-256. The manual says how to verify it by hand." >&2
fi
exec sh "$HERE/tonatiuh" install "$@"
