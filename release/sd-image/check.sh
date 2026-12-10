#!/bin/bash
# Checks an SD image already built, mounted read-only: it carries the Tonatiuh package of its version, the first-run unit
# (enabled) and its script (not the engine: the first run installs it), and nothing from the home and no secrets: the guardian with
# the blocklist over what could carry them (ours, etc, boot, root, home and cloud-init's) and no private key or SSH host key
# (a shared image cannot carry keys: they would be the same on every Pi).
# Also, the package the image carries has to be the one sealed by a rehearsal (its sum in a release/output/rehearsed-*), and the
# image's copy has to equal that package. A guardian that does not get to run (exits ≥2) is a failure.
# Usage: TONATIUH_BLOCKLIST=<file> check.sh <…-raspberrypi-arm64.img.xz> <sealed tonatiuh-<version>.tar.gz>   (sudo: loop and mount)
# Only in tests (with TONATIUH_TEST=1, or the old TONATIUH_PRUEBA=1): TONATIUH_SEALS=<folder> (or TONATIUH_SELLOS) instead of release/output.
set -uo pipefail
export LC_ALL=C
here=$(cd "$(dirname "$0")" && pwd); root=$(cd "$here/../.." && pwd)
xzimg=$(readlink -f "${1:?usage: check.sh <.img.xz image> <sealed package>}"); package=$(readlink -f "${2:?usage: check.sh <.img.xz image> <sealed package>}")
seals=$root/release/output; [ "${TONATIUH_TEST:-${TONATIUH_PRUEBA:-}}" != 1 ] || seals=${TONATIUH_SEALS:-${TONATIUH_SELLOS:-$seals}}
v=$(basename "$xzimg" | sed -n 's/^tonatiuh-\(.*\)-raspberrypi-arm64\.img\.xz$/\1/p'); [ -n "$v" ] || { echo "unexpected image name" >&2; exit 2; }
T=$(mktemp -d "$HOME/.cache/tonatiuh-producto/tmp/revisar-sd.XXXXXX"); M=$T/raiz; mkdir -p "$M"; loop=; failures=0
clean_up() { for m in "$M/boot/firmware" "$M"; do mountpoint -q "$m" && sudo umount -l "$m"; done; [ -n "$loop" ] && sudo losetup -d "$loop"; rm -rf "$T"; }
trap clean_up EXIT
ok() { echo "  ✓ $1"; }; fail() { echo "  ✗ $1"; failures=$((failures + 1)); }
echo "SD image $v"
sum=$(sha256sum "$package" | cut -d' ' -f1)
# «paquete <sum> <name>» is the seal's line format (release/rehearse.sh writes it)
grep -qsx "paquete $sum $(basename "$package")" "$seals"/rehearsed-* && ok "the package is one sealed by a rehearsal" || fail "the package is not one sealed by a rehearsal (its sum is in no rehearsed-*)"
(cd "$(dirname "$xzimg")" && sha256sum -c "$(basename "$xzimg").sha256" >/dev/null 2>&1) && ok "its .sha256 matches" || fail "its .sha256 does not match or is missing"
xz -dc "$xzimg" >"$T/imagen.img"
loop=$(sudo losetup -rfP --show "$T/imagen.img")
[[ $loop =~ ^/dev/loop[0-9]+$ ]] || { echo "unexpected loop: $loop" >&2; exit 2; }
sudo mount -o ro "${loop}p2" "$M" && sudo mount -o ro "${loop}p1" "$M/boot/firmware" || { echo "could not mount the image" >&2; exit 2; }

grep -qx "version=$v" "$M/opt/tonatiuh-paquete/$v/version.txt" 2>/dev/null && [ -s "$M/opt/tonatiuh-paquete/$v/tonatiuh-imagenes-$v.tar" ] &&
  ok "the $v package, with its images" || fail "the $v package is not complete"
[ -f "$M/etc/systemd/system/tonatiuh-first-run.service" ] && [ -L "$M/etc/systemd/system/multi-user.target.wants/tonatiuh-first-run.service" ] &&
  cmp -s "$here/tonatiuh-first-run.service" "$M/etc/systemd/system/tonatiuh-first-run.service" && ok "the first-run unit, enabled" || fail "no enabled first-run unit"
cmp -s "$here/first-run.sh" "$M/usr/local/lib/tonatiuh/first-run.sh" && ok "its script" || fail "no first-run script"
cmp -s "$here/tonatiuh-notice.service" "$M/etc/systemd/system/tonatiuh-notice.service" && cmp -s "$here/tonatiuh-notice.timer" "$M/etc/systemd/system/tonatiuh-notice.timer" &&
  ok "the note's unit and timer" || fail "no tonatiuh-notice.service or .timer"
mkdir -p "$T/sellado"; tar -xzf "$package" -C "$T/sellado" --no-same-owner
diff -r "$T/sellado/$v" "$M/opt/tonatiuh-paquete/$v" >/dev/null 2>&1 && ok "the image's package equals the sealed one" || fail "the image's package does not equal the sealed one"
[ ! -e "$M/opt/tonatiuh" ] && ok "Tonatiuh not installed (the first run installs it)" || fail "it already carries /opt/tonatiuh"

# no keys: neither SSH host keys nor private keys in what does not belong to a system package
found=; for k in "$M"/etc/ssh/ssh_host_*key; do [ -e "$k" ] && found=1; done
[ -z "$found" ] && ok "no SSH host keys (each Pi makes its own)" || fail "it carries SSH host keys"
private=$(sudo grep -rlE -- '-----BEGIN ([A-Z]+ )?PRIVATE KEY-----' "$M/etc" "$M/root" "$M/home" "$M/opt" "$M/usr/local" "$M/boot/firmware" "$M/var/lib/cloud" 2>/dev/null | sed "s|^$M||")
[ -z "$private" ] && ok "no private keys" || fail "private keys: $(tr '\n' ' ' <<<"$private")"

# nothing from the home: the guardian, with the blocklist, over what could carry it; the blocklist and gitleaks count
a=$T/arbol; mkdir -p "$a"
for d in opt/tonatiuh-paquete usr/local/lib/tonatiuh etc boot/firmware root home var/lib/cloud; do
  [ -e "$M/$d" ] && (cd "$M" && sudo cp -a --parents "$d" "$a") 2>/dev/null   # relative: without the mount's path
done
sudo chown -R "$(id -u):$(id -g)" "$a"; chmod -R u+rwX "$a"
# the SBOMs, flattened and without tzdata's zone catalog (usr/share/zoneinfo/): the rest of them is checked in full
while IFS= read -r -d '' j; do python3 -I "$here/sbom-for-guardian.py" "$j" >"${j%.json}.txt" && rm "$j" || fail "could not read the SBOM ${j#"$a"/}"; done < <(find "$a" -name '*.spdx.json' -print0)
TONATIUH_BLOCKLIST=${TONATIUH_BLOCKLIST:-${TONATIUH_LISTA_NEGRA:-}}   # 0.4: the Spanish name is an alias until 1.0
blocklist=(); [ -n "$TONATIUH_BLOCKLIST" ] && blocklist=(--blocklist "$TONATIUH_BLOCKLIST")
[ ${#blocklist[@]} -gt 0 ] || fail "without TONATIUH_BLOCKLIST the blocklist cannot be checked"
"$root/release/guardian/guardian.sh" "${blocklist[@]}" --tree "$a" >"$T/guardian" 2>&1; g=$?
home=$(grep -E ':(blocklist[a-z0-9-]*|lista-negra[a-z0-9-]*|gitleaks-[A-Za-z0-9-]+)$' "$T/guardian" | sed "s|$a||")
if [ "$g" -ge 2 ]; then fail "the guardian did not run (exited $g): $(head -1 "$T/guardian")"
elif [ -z "$home" ]; then ok "nothing from the home and no secrets (guardian with the blocklist)"
else fail "the guardian found: $(head -5 <<<"$home" | tr '\n' ' ')"; fi

"$root/release/clean.sh" "$a" >"$T/limpio" 2>&1 && ok "nothing from the laptop that built it and no build paths" || fail "it carries something from the laptop: $(head -3 "$T/limpio" | tr '\n' ' ')"

echo; [ "$failures" = 0 ] && echo "SD image: all green" || echo "SD image: $failures failed"; exit "$failures"
