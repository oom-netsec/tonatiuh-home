#!/bin/bash
# fetch.sh's guards, one case each (audit 0.4, R11): offline, with a fake curl that serves files from a folder.
set -u
aqui=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
fallos=0
ok() { echo "  ✓ $1"; }
mal() { echo "  ✗ $1"; fallos=$((fallos + 1)); }
check() { local caso=$1; shift; if "$@" >"$tmp/out" 2>&1; then ok "$caso"; else mal "$caso"; sed 's/^/      /' "$tmp/out"; fi; }
refuse() { local caso=$1 quiere=$2; shift 2; if ! "$@" >"$tmp/out" 2>&1 && grep -qF -- "$quiere" "$tmp/out"; then ok "$caso"; else mal "$caso (expected «$quiere»)"; sed 's/^/      /' "$tmp/out"; fi; }
mkdir -p "$tmp/bin" "$tmp/www" "$tmp/cache"
# the fake curl logs its arguments, one call per line
cat >"$tmp/bin/curl" <<'EOF'
#!/bin/bash
echo "$*" >>"$FAKE_WWW/../curl.log"; out=''; url=''
while [ $# -gt 0 ]; do case $1 in -o) out=$2; shift 2 ;; --proto | --proto-redir | --retry | --max-time) shift 2 ;; -*) shift ;; *) url=$1; shift ;; esac; done
f="$FAKE_WWW/${url##*/}"; [ -f "$f" ] || exit 22
cp "$f" "$out"
EOF
chmod +x "$tmp/bin/curl"
fetch() { PATH="$tmp/bin:$PATH" FAKE_WWW="$tmp/www" LAB_CACHE="$tmp/cache" LAB_PINS="$tmp/pins" "$aqui/fetch.sh" "$@"; }
fetchf() { LAB_SIGS="$tmp/firmas" fetch "$@"; }
printf 'vendor image\n' >"$tmp/www/img.bin"; suma=$(sha256sum "$tmp/www/img.bin" | cut -d' ' -f1)
printf '%s demo https://downloads.openwrt.org/x/img.bin official\n' "$suma" >"$tmp/pins"

echo "lab fetch: the cache"
printf 'corrupt\n' >"$tmp/cache/img.bin"
check "a cached file that does not match its pin is downloaded again" fetch demo
[ "$(sha256sum <"$tmp/cache/img.bin" | cut -d' ' -f1)" = "$suma" ] && ok "and the cache then holds the pinned file" || mal "the corrupt cached file was kept"

echo "lab fetch: https only"
grep -q -- "--proto =https --proto-redir =https .*img.bin" "$tmp/curl.log" 2>/dev/null && ok "the download allows https only, redirects included" || mal "the download's curl: $(grep img.bin "$tmp/curl.log" 2>/dev/null)"
# the real curl, with a file:// pin: the https-only flag refuses it
printf '%s demo file://%s/www/img.bin official\n' "$suma" "$tmp" >"$tmp/pins"; rm -f "$tmp/cache/img.bin"
if LAB_CACHE="$tmp/cache" LAB_PINS="$tmp/pins" "$aqui/fetch.sh" demo >"$tmp/out" 2>&1; then mal "a file:// url was downloaded"; else ok "a non-https url is not downloaded"; fi

echo "lab fetch: tofu"
printf -- '- demo https://downloads.openwrt.org/x/img.bin official\n' >"$tmp/pins"; cp "$tmp/pins" "$tmp/pins.before"; rm -f "$tmp/cache/img.bin"
refuse "an official pin without a sum is refused, not pinned on first use" "has no sum" fetch demo
cmp -s "$tmp/pins" "$tmp/pins.before" && [ ! -e "$tmp/cache/img.bin" ] && ok "and the pins file and the cache are untouched" || mal "pins or cache changed"

echo "lab fetch: signatures"
printf '%s demo https://downloads.openwrt.org/x/img.bin official\n' "$suma" >"$tmp/pins"; rm -f "$tmp/cache/img.bin"
# gpg: the key file holds the pinned key and another one; the checksum file is signed by the other
export GNUPGHOME="$tmp/gpg"; mkdir -m 700 "$GNUPGHOME"
gpg -q --batch --passphrase "" --quick-gen-key "pinned <pinned@example.invalid>" ed25519 sign never >/dev/null 2>&1
gpg -q --batch --passphrase "" --quick-gen-key "other <other@example.invalid>" ed25519 sign never >/dev/null 2>&1
fpr=$(gpg --with-colons --list-keys pinned@example.invalid 2>/dev/null | awk -F: '$1 == "fpr" { print $10; exit }')
gpg -q --armor --export 2>/dev/null >"$tmp/www/key.asc"
printf '%s *img.bin\n' "$suma" >"$tmp/www/sums"; gpg -q --batch --armor --local-user other@example.invalid --detach-sign -o "$tmp/www/sums.asc" "$tmp/www/sums" 2>/dev/null
unset GNUPGHOME
printf 'demo gpg https://downloads.openwrt.org/x/sums https://downloads.openwrt.org/x/sums.asc https://downloads.openwrt.org/x/key.asc %s\n' "$fpr" >"$tmp/firmas"
refuse "gpg: a valid signature by a key other than the pinned one is refused" "signature" fetchf demo
# openssl: the pinned key, but the checksum file changed after signing (it still lists the sum)
rm -f "$tmp/cache/img.bin"; openssl genrsa -out "$tmp/rsa.key" 2048 2>/dev/null; openssl rsa -in "$tmp/rsa.key" -pubout -out "$tmp/www/vendor.pub" 2>/dev/null
printf 'SHA256 (img.bin) = %s\n' "$suma" >"$tmp/www/sums2"
openssl dgst -sha256 -sign "$tmp/rsa.key" "$tmp/www/sums2" | openssl base64 >"$tmp/www/sums2.sig"; printf 'x\n' >>"$tmp/www/sums2"
printf 'demo openssl https://pkg.opnsense.org/x/sums2 https://pkg.opnsense.org/x/sums2.sig https://pkg.opnsense.org/x/vendor.pub %s\n' "$(sha256sum "$tmp/www/vendor.pub" | cut -d' ' -f1)" >"$tmp/firmas"
refuse "openssl: a checksum file changed after signing is refused" "signature" fetchf demo
[ ! -e "$tmp/cache/img.bin" ] && ok "and nothing is left in the cache" || mal "a download with a bad signature stayed in the cache"
# verification 0.4, VR7: the checksum file, its signature and the vendor key are https only too, redirects included
sin=$(for u in sums sums.asc key.asc sums2 sums2.sig vendor.pub; do grep -q -- "--proto =https --proto-redir =https .* [^ ]*/$u\$" "$tmp/curl.log" || echo "$u"; done)
[ -z "$sin" ] && ok "the checksum, signature and key downloads allow https only" || mal "downloaded without https-only: $sin"
echo; [ "$fallos" -eq 0 ] && echo "lab fetch: all green" || echo "lab fetch: $fallos failed"; [ "$fallos" -eq 0 ]
