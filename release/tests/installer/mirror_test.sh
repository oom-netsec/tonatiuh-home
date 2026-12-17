#!/bin/bash
# A distribution mirror halfway through a sync («Hash Sum mismatch», a 5xx) fails now and then, for a real user too: the
# installer retries the index refresh and each package install up to 3 times, with a short wait. If it keeps
# failing, it stops with a clear message and, if the refresh failed, without having touched anything.
source "$(dirname "$0")/common.sh"
echo "failing mirror"
# fake apt-get: «update» fails the first $STATE/failures times (like a mirror halfway through a sync); install installs
apt_mirror() {
  : >"$STATE/packages"; echo "$1" >"$STATE/failures"; fake sleep 'exit 0'
  fake apt-get 'case "$1" in
    update) n=$(cat "$STATE/failures"); if [ "$n" -gt 0 ]; then echo $((n - 1)) >"$STATE/failures"; echo "E: Failed to fetch http://mirror.invalid/dists/x  Hash Sum mismatch" >&2; exit 100; fi ;;
    install) p=${*: -1}; echo "$p" >>"$STATE/packages"; [ "$p" = docker.io ] && echo 27.3.1 >"$STATE/docker" ;;
  esac; exit 0'
}
setup debian-13; apt_mirror 2
tonatiuh instalar --si --instalar-motor --cortafuegos no >"$tmp/s" 2>&1 && grep -q '^Listo:' "$tmp/s" && ok "two mirror failures and then fine: it installs" || fail "did not recover: $(sed -n '$p' "$tmp/s")"
[ "$(grep -c '^apt-get update' "$LOG")" = 3 ] && ok "refreshed 3 times" || fail "refreshed $(grep -c '^apt-get update' "$LOG") times"
grep -q '^sleep ' "$LOG" && ok "waits between attempts" || fail "did not wait between attempts"

setup debian-13; apt_mirror 99; before=$(snapshot)
if tonatiuh instalar --si --instalar-motor --cortafuegos no >"$tmp/s" 2>&1; then fail "with the mirror down it should not install"; else
  grep -q 'el espejo de tu distro falló' "$tmp/s" && grep -q 'vuelve a intentar en unos minutos' "$tmp/s" && ok "stops with a clear message" || fail "message: $(grep tonatiuh: "$tmp/s")"; fi
[ "$(grep -c '^apt-get update' "$LOG")" = 3 ] && ok "and no more than 3 attempts" || fail "tried $(grep -c '^apt-get update' "$LOG") times"
[ "$(snapshot)" = "$before" ] && [ ! -e "$ROOT" ] && ok "leaving nothing half done: the system was not touched" || fail "left something: $(diff <(echo "$before") <(snapshot) | head -3)"

# dnf (Fedora): a package install fails once and then works
setup fedora-45; : >"$STATE/rpm"; echo 1 >"$STATE/failures"; fake sleep 'exit 0'
fake dnf 'p=${*: -1}; n=$(cat "$STATE/failures"); if [ "$n" -gt 0 ]; then echo 0 >"$STATE/failures"; echo "Error: Failed to download metadata for repo" >&2; exit 1; fi
  echo "$p" >>"$STATE/rpm"; [ "$p" = podman ] && echo 5.4.0 >"$STATE/podman"; exit 0'
tonatiuh instalar --si --instalar-motor --cortafuegos no >"$tmp/s" 2>&1 && grep -q '^Listo:' "$tmp/s" && ok "dnf: one mirror failure and then fine" || fail "dnf did not recover: $(sed -n '$p' "$tmp/s")"

# zypper (openSUSE): a repository it cannot reach (a third-party one, like the openh264 codecs) is skipped, the package installs from
# the others, and zypper exits 106; that is not a failure, and retrying gets 106 again (verification 0.5c)
setup opensuse-tumbleweed; : >"$STATE/rpm"; fake sleep 'exit 0'
fake zypper 'case " $* " in *" install "*) p=${*: -1}; echo "$p" >>"$STATE/rpm"; [ "$p" = podman ] && echo 5.4.0 >"$STATE/podman"
  echo "Warning: Skipping repository '"'"'Open H.264 Codec'"'"' because of the above error." >&2; exit 106 ;; esac; exit 0'
tonatiuh instalar --si --instalar-motor --cortafuegos no >"$tmp/s" 2>&1 && grep -q '^Listo:' "$tmp/s" && ok "zypper: a skipped repository (exit 106) and the package installed: it goes on" || fail "zypper 106: $(sed -n '$p' "$tmp/s")"
[ "$(grep -c '^zypper .*install' "$LOG")" = 2 ] && ok "zypper: once per package, no retries" || fail "zypper ran install $(grep -c '^zypper .*install' "$LOG") times"
# 106 says only that a repository was skipped: if the package did not install (it was in that one), the attempt failed, and the
# message names the repository
setup opensuse-tumbleweed; : >"$STATE/rpm"; fake sleep 'exit 0'
fake zypper 'case " $* " in *" install "*) echo "Warning: Skipping repository '"'"'Open H.264 Codec'"'"' because of the above error." >&2; exit 106 ;; esac; exit 0'
tonatiuh instalar --si --instalar-motor --cortafuegos no >"$tmp/s" 2>&1 && fail "zypper 106 without the package: it should stop" ||
  { grep -q 'el espejo de tu distro falló (zypper, 3 intentos)' "$tmp/s" && grep -q 'zypper se saltó el repositorio «Open H.264 Codec» y podman no quedó instalado' "$tmp/s" &&
    ok "zypper: 106 and the package not installed: fails, naming the skipped repository" || fail "zypper 106 without the package: $(grep -v '^Warning' "$tmp/s" | tail -3)"; }
[ "$(grep -c '^zypper .*install' "$LOG")" = 3 ] && ok "zypper: that attempt retried, 3 in all" || fail "zypper ran install $(grep -c '^zypper .*install' "$LOG") times"
# any other failure is still retried and stops
setup opensuse-tumbleweed; : >"$STATE/rpm"; fake sleep 'exit 0'; fake zypper 'case " $* " in *" install "*) exit 8 ;; esac; exit 0'
tonatiuh instalar --si --instalar-motor --cortafuegos no >"$tmp/s" 2>&1 && fail "zypper 8: it should stop" ||
  { grep -q 'el espejo de tu distro falló (zypper, 3 intentos)' "$tmp/s" && ok "zypper: another failure (8) still stops after 3 attempts" || fail "zypper 8: $(grep tonatiuh: "$tmp/s")"; }
finish "failing mirror"
