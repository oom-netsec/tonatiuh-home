#!/bin/bash
# Offline checks for the vendor lab: nothing is downloaded and no VM or container runs.
set -u
aqui=$(cd "$(dirname "$0")" && pwd)
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
fallos=0
ok() { echo "  ✓ $1"; }
mal() { echo "  ✗ $1"; fallos=$((fallos + 1)); }
check() { local caso=$1; shift; if "$@" >"$tmp/out" 2>&1; then ok "$caso"; else mal "$caso"; sed 's/^/      /' "$tmp/out"; fi; }
refuse() { local caso=$1 quiere=$2; shift 2; if ! "$@" >"$tmp/out" 2>&1 && grep -qF -- "$quiere" "$tmp/out"; then ok "$caso"; else mal "$caso (expected «$quiere»)"; sed 's/^/      /' "$tmp/out"; fi; }

TARGETS="openwrt routeros opnsense unifi omada snmp"

echo "lab: pins"
# <sha256 or -> <name> <https url> <official|tofu>: official sums are copied from the vendor's own checksum; tofu means the
# vendor publishes none, so the first download is pinned and every later one must match it
pins_ok() {
  awk '!/^#/ && NF {
    if (NF != 4) { print "fields: " $0; bad = 1; next }
    if ($1 != "-" && $1 !~ /^[0-9a-f]{64}$/) { print "sum: " $2; bad = 1 }
    if ($3 !~ /^https:\/\//) { print "not https: " $2; bad = 1 }
    if ($4 != "official" && $4 != "tofu") { print "source: " $2; bad = 1 }
    if ($4 == "official" && $1 == "-") { print "official without a sum: " $2; bad = 1 }
  } END { exit bad }' "$aqui/pins.txt"
}
check "every pin has a sum (or is tofu), an https url and its source" pins_ok
# official hosts only: never a mirror or a community image
hosts_ok() { awk '!/^#/ && NF { split($3, u, "/"); print u[3] }' "$aqui/pins.txt" |
  grep -vxE 'downloads\.openwrt\.org|download\.mikrotik\.com|pkg\.opnsense\.org|fw-download\.ubnt\.com|static\.tp-link\.com' && return 1 || return 0; }
check "every pin comes from its vendor's own host" hosts_ok

echo "lab: fetch.sh"
# a fake curl that serves files from a folder: no network
mkdir -p "$tmp/bin" "$tmp/www" "$tmp/cache"
cat >"$tmp/bin/curl" <<'EOF'
#!/bin/bash
out=''; url=''
while [ $# -gt 0 ]; do case $1 in -o) out=$2; shift 2 ;; -*) shift ;; *) url=$1; shift ;; esac; done
f="$FAKE_WWW/${url##*/}"; [ -f "$f" ] || exit 22
if [ -n "$out" ]; then cp "$f" "$out"; else cat "$f"; fi
EOF
chmod +x "$tmp/bin/curl"
printf 'vendor image\n' >"$tmp/www/img.bin"
suma=$(sha256sum "$tmp/www/img.bin" | cut -d' ' -f1)
fetch() { PATH="$tmp/bin:$PATH" FAKE_WWW="$tmp/www" LAB_CACHE="$tmp/cache" LAB_PINS="$tmp/pins" "$aqui/fetch.sh" "$@"; }
printf '%s demo https://downloads.openwrt.org/x/img.bin official\n' "$suma" >"$tmp/pins"
check "an official pin downloads and matches" fetch demo
check "a cached file is checked again and kept" fetch demo
printf '%s demo https://downloads.openwrt.org/x/img.bin official\n' "$(printf '%064d' 0)" >"$tmp/pins"; rm -f "$tmp/cache/img.bin"
refuse "a download that does not match its pin is refused" "does not match" fetch demo
[ ! -e "$tmp/cache/img.bin" ] && ok "and nothing is left in the cache" || mal "a bad download stayed in the cache"
printf -- '- demo https://static.tp-link.com/x/img.bin tofu\n' >"$tmp/pins"
check "a tofu pin is recorded on the first download" fetch demo
grep -q "^$suma demo " "$tmp/pins" && ok "with its sum in the pins file" || mal "the tofu sum was not recorded"
printf 'changed\n' >"$tmp/www/img.bin"; rm -f "$tmp/cache/img.bin"
refuse "after that, a different file is refused" "does not match" fetch demo
refuse "an unknown name is refused" "unknown" fetch nada

echo "lab: vendor signatures"
# signatures.txt: <name> <kind gpg|openssl> <checksum file url> <signature url> <key url> <key pin>; the key pin is the GPG
# fingerprint or the SHA-256 of the PEM key. fetch.sh verifies the signature, then that the signed file lists the pinned sum.
printf 'vendor image\n' >"$tmp/www/img.bin"; suma=$(sha256sum "$tmp/www/img.bin" | cut -d' ' -f1)
printf '%s demo https://downloads.openwrt.org/x/img.bin official\n' "$suma" >"$tmp/pins"; rm -f "$tmp/cache/img.bin"
export GNUPGHOME="$tmp/gpg"; mkdir -m 700 "$GNUPGHOME"
gpg -q --batch --passphrase "" --quick-gen-key "lab test <lab@example.invalid>" ed25519 sign never >/dev/null 2>&1
fpr=$(gpg --with-colons --list-keys 2>/dev/null | awk -F: '$1 == "fpr" { print $10; exit }')
gpg -q --armor --export 2>/dev/null >"$tmp/www/key.asc"
printf '%s *img.bin\n' "$suma" >"$tmp/www/sums"; gpg -q --batch --armor --detach-sign -o "$tmp/www/sums.asc" "$tmp/www/sums" 2>/dev/null
unset GNUPGHOME
firma() { printf 'demo gpg https://downloads.openwrt.org/x/sums https://downloads.openwrt.org/x/sums.asc https://downloads.openwrt.org/x/key.asc %s\n' "$1" >"$tmp/firmas"; }
fetchf() { LAB_SIGS="$tmp/firmas" fetch "$@"; }
firma "$fpr"; check "gpg: a good signature over a file that lists the sum" fetchf demo
firma "$(printf '%040d' 0)"; rm -f "$tmp/cache/img.bin"; refuse "gpg: a key with another fingerprint is refused" "fingerprint" fetchf demo
firma "$fpr"; cp "$tmp/www/sums" "$tmp/sums.bak"; printf 'x\n' >>"$tmp/www/sums"; rm -f "$tmp/cache/img.bin"
refuse "gpg: a checksum file changed after signing is refused" "signature" fetchf demo
cp "$tmp/sums.bak" "$tmp/www/sums"
openssl genrsa -out "$tmp/rsa.key" 2048 2>/dev/null; openssl rsa -in "$tmp/rsa.key" -pubout -out "$tmp/www/vendor.pub" 2>/dev/null
printf 'SHA256 (img.bin) = %s\n' "$suma" >"$tmp/www/sums2"
openssl dgst -sha256 -sign "$tmp/rsa.key" "$tmp/www/sums2" | openssl base64 >"$tmp/www/sums2.sig"
kp=$(sha256sum "$tmp/www/vendor.pub" | cut -d' ' -f1)
firma2() { printf 'demo openssl https://pkg.opnsense.org/x/sums2 https://pkg.opnsense.org/x/sums2.sig https://pkg.opnsense.org/x/vendor.pub %s\n' "$1" >"$tmp/firmas"; }
firma2 "$kp"; rm -f "$tmp/cache/img.bin"; check "openssl: a good signature over a file that lists the sum" fetchf demo
firma2 "$(printf '%064d' 0)"; rm -f "$tmp/cache/img.bin"; refuse "openssl: a key with another sum is refused" "key" fetchf demo
firma2 "$kp"; printf 'SHA256 (img.bin) = %064d\n' 0 >"$tmp/www/sums2"; openssl dgst -sha256 -sign "$tmp/rsa.key" "$tmp/www/sums2" | openssl base64 >"$tmp/www/sums2.sig"; rm -f "$tmp/cache/img.bin"
refuse "a signed file that lists another sum is refused" "does not list" fetchf demo
sig_pins() { awk '!/^#/ && NF { print $1 }' "$aqui/signatures.txt" | sort | tr '\n' ' '; }
[ "$(sig_pins)" = "openwrt opnsense " ] && ok "OpenWrt and OPNsense have their vendor signatures pinned" || mal "signatures.txt: $(sig_pins)"

echo "lab: targets"
for t in $TARGETS; do
  f="$aqui/targets/$t.sh"
  if [ -f "$f" ] && bash -n "$f" && grep -q '^up()' "$f" && grep -q '^smoke()' "$f" && grep -q '^RAM_MB=' "$f" && grep -q '^DISK_MB=' "$f"; then
    ok "$t: up, smoke, RAM and disk"
  else mal "$t: targets/$t.sh needs up(), smoke(), RAM_MB and DISK_MB"; fi
  grep -q "| \`$t\` |" "$aqui/README.md" && ok "$t: in the README table" || mal "$t: missing from the README table"
done
refuse "lab.sh refuses an unknown target" "unknown target" "$aqui/lab.sh" nada

echo "lab: no credentials in the repository"
# passwords, keys and secrets are generated per run in the run folder; the repo only names the variables
creds_ok() { ! grep -rnE "(password|passwd|secret|community|authpass|privpass)[\"']?[[:space:]]*[:=][[:space:]]*[\"'][^\"'\$]{4,}" "$aqui" --include='*.sh' --include='*.py' --include='*.json' --include='*.conf' | grep -v lab_test.sh; }
check "no literal password, secret or community" creds_ok

echo "lab: snmp seed"
seed() { python3 -I "$aqui/snmp/passpersist.py" "$aqui/snmp/seed.txt" "$@"; }
# pass_persist protocol: PING → PONG; get <oid> → oid, type, value; getnext walks in OID order (numeric, not text)
proto() { printf 'PING\nget\n.1.3.6.1.2.1.2.2.1.2.1\ngetnext\n.1.3.6.1.2.1.2.2.1.2.9\ngetnext\n.1.3.6.1.2.1.2.2.1.2.10\n' | seed; }
proto >"$tmp/pp"
[ "$(sed -n 1p "$tmp/pp")" = PONG ] && ok "PING answers PONG" || mal "PING"
[ "$(sed -n 2,4p "$tmp/pp" | tr '\n' '|')" = ".1.3.6.1.2.1.2.2.1.2.1|string|port1|" ] && ok "get returns a seeded value" || { mal "get"; cat "$tmp/pp"; }
[ "$(sed -n 5p "$tmp/pp")" = ".1.3.6.1.2.1.2.2.1.2.10" ] && ok "getnext orders OIDs numerically (…2.9 → …2.10)" || { mal "getnext order"; cat "$tmp/pp"; }
# with a prefix (one pass_persist per subtree), getnext never leaves it: snmpd moves on to the next registration itself
printf 'getnext\n.1.3.6.1.2.1.2.2.1.20.10\n' | seed .1.3.6.1.2.1.2 >"$tmp/pp"
[ "$(cat "$tmp/pp")" = NONE ] && ok "getnext stops at the end of its prefix" || { mal "getnext left its prefix"; cat "$tmp/pp"; }
printf 'get\n.1.3.6.1.2.1.31.1.1.1.1.1\n' | seed .1.3.6.1.2.1.2 >"$tmp/pp"
[ "$(cat "$tmp/pp")" = NONE ] && ok "get outside the prefix is NONE" || mal "get outside the prefix"
for mib in "IF-MIB .1.3.6.1.2.1.2.2.1" "IF-MIB/ifXTable .1.3.6.1.2.1.31.1.1.1" "BRIDGE-MIB .1.3.6.1.2.1.17.4.3.1" "Q-BRIDGE-MIB .1.3.6.1.2.1.17.7.1.2.2.1" \
  "LLDP-MIB .1.0.8802.1.1.2.1.4.1.1" "POWER-ETHERNET-MIB .1.3.6.1.2.1.105.1.1.1" "ENTITY-SENSOR-MIB .1.3.6.1.2.1.99.1.1.1"; do
  grep -q "^${mib#* }\." "$aqui/snmp/seed.txt" && ok "seed has ${mib% *}" || mal "seed lacks ${mib% *}"
done

# every variable a target's smoke() expands is one it sets, one run.env or common.sh gives, or a positional: a renamed local that
# is left unset turns a check into one about nothing (omada.sh asked /sites//clients after «sitio» became «site»)
known=" $(sed -n 's/^\([A-Z_]*\)=.*/\1/p' "$aqui/common.sh" | tr '\n' ' ') $(grep -o '^[A-Z_]*=' "$aqui/common.sh" | tr -d = | tr '\n' ' ') R TARGET LAN_HOST LAN_VENDOR CLIENT_MAC aqui "
for t in "$aqui"/targets/*.sh; do
  body=$(awk '/^smoke\(\)/ { on = 1 } on { print } on && /^}/ { exit }' "$t")
  set_here=" $(grep -oE '(local [a-z_ ]+|[a-z_]+=)' <<<"$body" | sed 's/^local //; s/=$//' | tr '\n' ' ') $(grep -oE '^ *[A-Z_]+=' "$t" | tr -d ' =' | tr '\n' ' ') $(grep -oE '\bLAB_[A-Z_]+|\bP_[A-Z_]+|\b[A-Z]+_CLIENT_[A-Z_]+' "$aqui/common.sh" "$t" | sed 's/.*://' | tr '\n' ' ') "
  unset_vars=$(sed "s/'[^']*'//g" <<<"$body" | grep -oE '\$\{?[a-z_]+' | tr -d '${' | sort -u | while read -r v; do case "$known$set_here" in *" $v "*) ;; *) echo "$v" ;; esac; done)
  [ -z "$unset_vars" ] && ok "${t##*/}: smoke() expands only variables it has" || { echo "  ✗ ${t##*/}: smoke() expands unset: $unset_vars"; fallos=$((fallos + 1)); }
done

# OpenWrt: the read-only user's password is stored as SHA-512 crypt ($6$), which rpcd's crypt() takes (audit 0.4, D5): never MD5-crypt
grep -q "openssl passwd -6" "$aqui/targets/openwrt.sh" && ! grep -q "openssl passwd -1" "$aqui/targets/openwrt.sh" &&
  ok "openwrt.sh: the rpcd user's hash is SHA-512 crypt (-6), not MD5-crypt" || mal "openwrt.sh: the rpcd user's hash is not made with openssl passwd -6"

echo "lab: cached images, keys and stopping (audit 0.4)"
# common.sh sourced on its own, with a fake HOME, a fake matrix folder and no qemu, genisoimage or ssh-keygen: nothing starts
mkdir -p "$tmp/h" "$tmp/fm" "$tmp/nobin"; for b in qemu-system-x86_64 qemu-img genisoimage ssh-keygen; do printf '#!/bin/sh\nexit 1\n' >"$tmp/nobin/$b"; chmod +x "$tmp/nobin/$b"; done
: >"$tmp/fm/proxy.py"; printf '#!/bin/sh\necho "$1" >>"%s/fetched"; exit 1\n' "$tmp" >"$tmp/fm/fetch.sh"; chmod +x "$tmp/fm/fetch.sh"
common() { HOME="$tmp/h" PATH="$tmp/nobin:$PATH" TARGET=t aqui="$aqui" bash -c '. "$aqui/common.sh"; MATRIZ='"$tmp/fm"'; mkdir -p "$R"; '"$1"; }
# R25: a cached lab host image is checked against its pin on every use (fetch.sh does it), not only when it is missing
mkdir -p "$tmp/h/.cache/tonatiuh-producto/vm"; echo tampered >"$tmp/h/.cache/tonatiuh-producto/vm/debian13-amd64.qcow2"; rm -f "$tmp/fetched"
common 'P_PROXY=1 P_SSH=2 P_API=3 P_LAN_A=4 P_LAN_B=5 labhost_up 512' >/dev/null 2>&1
grep -qx debian13-amd64 "$tmp/fetched" 2>/dev/null && ok "a cached lab host image goes through fetch.sh (its pin) every time" || mal "a cached lab host image was used without checking its pin"
# R25: OPNsense's unpacked image is compared with the verified download on every use, not trusted for being newer
mkdir -p "$tmp/fl"; echo "opnsense image" | bzip2 >"$tmp/fl/img.bz2"; printf '#!/bin/sh\necho %s/fl/img.bz2\n' "$tmp" >"$tmp/fl/fetch.sh"; chmod +x "$tmp/fl/fetch.sh"
echo tampered >"$tmp/fl/img"; touch -d '+1 hour' "$tmp/fl/img"
HOME="$tmp/h" PATH="$tmp/nobin:$PATH" TARGET=opnsense aqui="$aqui" bash -c '. "$aqui/common.sh"; . "$aqui/targets/opnsense.sh"; aqui='"$tmp/fl"'; mkdir -p "$R"; up' >/dev/null 2>&1
[ "$(cat "$tmp/fl/img")" = "opnsense image" ] && ok "a changed unpacked OPNsense image is unpacked again" || mal "a changed unpacked OPNsense image was used"
# R27: the vendor's key file must hold the pinned key and nothing else
export GNUPGHOME="$tmp/gpg2"; mkdir -m 700 "$GNUPGHOME"
for u in one two; do gpg -q --batch --passphrase "" --quick-gen-key "lab $u <$u@example.invalid>" ed25519 sign never >/dev/null 2>&1; done
fpr1=$(gpg --with-colons --list-keys 2>/dev/null | awk -F: '$1 == "fpr" { print $10; exit }')
gpg -q --armor --export 2>/dev/null >"$tmp/www/two.asc"; gpg -q --armor --export "$fpr1" 2>/dev/null >"$tmp/www/one.asc"; unset GNUPGHOME
mkdir -m 700 "$tmp/gpgshow"; mkdir -p "$tmp/kr" "$tmp/src"
apt() { common 'H() { PATH='"$tmp/bin"':$PATH FAKE_WWW='"$tmp/www"' GNUPGHOME='"$tmp/gpgshow"' bash -c "$(sed "s|/usr/share/keyrings|'"$tmp/kr"'|g; s|/etc/apt/sources.list.d|'"$tmp/src"'|g" <<<"$*")"; }; apt_repo demo https://x.invalid/'"$1"' '"$fpr1"' "https://x.invalid/deb stable main"'; }
refuse "apt_repo: a key file with the pinned key plus another is refused" "pinned fingerprint" apt two.asc
check "apt_repo: a key file with only the pinned key is accepted" apt one.asc
# R28: down_all kills only what this run started: a pid file pointing at an unrelated process leaves it alone
sleep 60 & other=$!
python3 -c 'import time; time.sleep(60)' qemu-system-x86_64 -pidfile "$tmp/h/.cache/tonatiuh-producto/lab/run/t/vm.pid" & ours=$!
common "echo $other >\"\$R/stale.pid\"; echo $ours >\"\$R/vm.pid\"; down_all" >/dev/null 2>&1
kill -0 "$other" 2>/dev/null && ok "down_all leaves an unrelated process alone (a stale pid file)" || mal "down_all killed an unrelated process"
sleep 1; kill -0 "$ours" 2>/dev/null && mal "down_all did not stop this run's qemu" || ok "down_all stops this run's qemu"
kill "$other" "$ours" 2>/dev/null
# R28: Ctrl-C or TERM during «all» stops what it started (a copy of lab.sh with a fake target whose «VM» waits)
mkdir -p "$tmp/lab/targets"; cp "$aqui/lab.sh" "$aqui/common.sh" "$tmp/lab/"
cat >"$tmp/lab/targets/fake.sh" <<'EOF'
RAM_MB=1
DISK_MB=1
up() { python3 -c 'import time; time.sleep(60)' qemu-system-x86_64 -pidfile "$R/fake.pid" & echo $! >"$R/fake.pid"; sleep 30 & wait $!; }
smoke() { :; }
EOF
HOME="$tmp/h" "$tmp/lab/lab.sh" fake all >/dev/null 2>&1 & lab=$!
for _ in $(seq 50); do [ -s "$tmp/h/.cache/tonatiuh-producto/lab/run/fake/fake.pid" ] && break; sleep 0.1; done
vmpid=$(cat "$tmp/h/.cache/tonatiuh-producto/lab/run/fake/fake.pid" 2>/dev/null); kill -TERM "$lab"; wait "$lab" 2>/dev/null; sleep 1
[ -n "$vmpid" ] && ! kill -0 "$vmpid" 2>/dev/null && ok "TERM during «all»: the run's VM is stopped" || { mal "TERM during «all» left the VM running"; kill "$vmpid" 2>/dev/null; }
[ ! -e "$tmp/h/.cache/tonatiuh-producto/lab/run/fake" ] && ok "and its run folder is gone" || mal "the run folder stayed"
# verification 0.4, VR7: the same for «up» alone, and for Ctrl-C (INT; job control on, or a background job would ignore INT)
for c in "up TERM" "all INT"; do
  set -m; HOME="$tmp/h" "$tmp/lab/lab.sh" fake ${c% *} >/dev/null 2>&1 & lab=$!; set +m
  for _ in $(seq 50); do [ -s "$tmp/h/.cache/tonatiuh-producto/lab/run/fake/fake.pid" ] && break; sleep 0.1; done
  vmpid=$(cat "$tmp/h/.cache/tonatiuh-producto/lab/run/fake/fake.pid" 2>/dev/null); kill -"${c#* }" "$lab"; wait "$lab" 2>/dev/null; sleep 1
  [ -n "$vmpid" ] && ! kill -0 "$vmpid" 2>/dev/null && ok "${c#* } during «${c% *}»: the run's VM is stopped" || { mal "${c#* } during «${c% *}» left the VM running"; kill "$vmpid" 2>/dev/null; }
done

echo
[ "$fallos" -eq 0 ] && echo "lab: all green" || echo "lab: $fallos red"
[ "$fallos" -eq 0 ]
