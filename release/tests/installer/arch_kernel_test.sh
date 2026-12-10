#!/bin/bash
# Arch: the installer's «pacman -Syu» can bring a new kernel, and then the running kernel's modules are gone and the engine
# does not start until a reboot. The installer stops cleanly before installing the engine, gives the exact command to run again
# after rebooting (exits with 3) and, run again, finishes without recording anything twice. If someone changes their mind halfway, uninstalling leaves everything as it was.
source "$(dirname "$0")/common.sh"
echo "Arch with a new kernel"
args=(--si --instalar-motor --cortafuegos no)
arch_with_new_kernel() {
  setup arch; mkdir -p "$SYS/usr/lib/modules/x86_64"; : >"$STATE/pacman-pkgs"
  # the first -Syu changes the kernel: the running one's modules go (uname -r gives x86_64 in the tests); the second brings nothing
  fake pacman 'case "$1" in
    -Syu) [ -d "$TONATIUH_SISTEMA/usr/lib/modules/x86_64-new" ] || rm -rf "$TONATIUH_SISTEMA/usr/lib/modules/x86_64"; mkdir -p "$TONATIUH_SISTEMA/usr/lib/modules/x86_64-new";;
    -S) echo "$3" >>"$STATE/pacman-pkgs"; [ "$3" = docker ] && echo 29.10.1 >"$STATE/docker";;
    -Qq) cat "$STATE/pacman-pkgs";; esac; exit 0'
  fake sleep 'exit 0'
}
arch_with_new_kernel; before=$(snapshot | grep -v usr/lib/modules)
tonatiuh instalar "${args[@]}" >"$tmp/s" 2>&1; e=$?
[ $e = 3 ] && ok "stops with 3" || fail "exited with $e: $(sed -n "\$p" "$tmp/s")"
grep -qF "Arch actualizó el kernel" "$tmp/s" && grep -qF "sudo sh $PKG/install.sh ${args[*]}" "$tmp/s" && ok "says to reboot, and the exact command" || fail "message: $(grep tonatiuh: "$tmp/s")"
! grep -q '^pacman -S ' "$LOG" && ! grep -q '^docker load' "$LOG" && ok "before installing the engine" || fail "went on: $(grep -E '^(pacman -S |docker load)' "$LOG" | head -2)"
grep -qF "si se actualiza el kernel" <(tonatiuh instalar --plan 2>&1) && ok "the plan warns about it" || fail "the plan does not warn about it"
# reboot: the new kernel runs and its modules are there
mkdir -p "$SYS/usr/lib/modules/x86_64"
if tonatiuh instalar "${args[@]}" >"$tmp/s" 2>&1 && grep -q '^Listo:' "$tmp/s"; then ok "run again after the reboot, it finishes"; else fail "run again: $(sed -n "\$p" "$tmp/s")"; fi
[ -z "$(awk "n[\$0]++ == 1" "$ROOT/install.json")" ] && ok "nothing recorded twice" || fail "repeated: $(awk "n[\$0]++ == 1" "$ROOT/install.json" | head -3)"
# changing your mind halfway: uninstalling leaves the system as it was (except what -Syu upgraded, which is not undone)
arch_with_new_kernel; before=$(snapshot | grep -v usr/lib/modules)
tonatiuh instalar "${args[@]}" >/dev/null 2>&1
echo "borrar datos" >"$TONATIUH_TTY"
tonatiuh desinstalar --si --borrar-datos >"$tmp/d" 2>&1 && ok "uninstalling halfway works" || fail "uninstall: $(sed -n "\$p" "$tmp/d")"
[ "$(snapshot | grep -v usr/lib/modules)" = "$before" ] && ok "left as it was" || fail "left: $(diff <(echo "$before") <(snapshot | grep -v usr/lib/modules) | head -5)"
finish "Arch with a new kernel"
