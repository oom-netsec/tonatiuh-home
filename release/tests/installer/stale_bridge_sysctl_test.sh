#!/bin/bash
# netavark (Podman) writes /run/sysctl.d/10-netavark-<bridge>.conf for each bridge it creates and leaves it when «down» removes the
# network; udev applies it to the next bridge with that name. An «internal» network's file says forwarding = 0, and after a
# down/up the names come back in another order: the edge's bridge can get it and the host no longer reaches the panel (the update
# cell on fedora45, a flake). Before any «up», the CLI removes the files of bridges that no longer exist, and only those.
source "$(dirname "$0")/common.sh"
echo "stale netavark sysctl files"

# docker that, on «up», records which netavark files are still there
wrap_up_probe() {
  mv "$FAKES/docker" "$FAKES/docker.real"
  printf '#!/bin/bash\ncase " $* " in *" up "*) ls "%s/run/sysctl.d" >"%s/at-up" 2>/dev/null;; esac\nexec "%s/docker.real" "$@"\n' \
    "$SYS" "$STATE" "$FAKES" >"$FAKES/docker"
  chmod +x "$FAKES/docker"
}
stale() { # the leftovers of a «down»: podman2 is gone, podman1 still exists, and someone else's file
  mkdir -p "$SYS/run/sysctl.d" "$SYS/sys/class/net/podman1"
  printf 'net/ipv4/conf/podman2/forwarding = 0\n' >"$SYS/run/sysctl.d/10-netavark-podman2.conf"
  printf 'net/ipv4/conf/podman1/forwarding = 0\n' >"$SYS/run/sysctl.d/10-netavark-podman1.conf"
  printf 'vm.swappiness = 10\n' >"$SYS/run/sysctl.d/99-someone.conf"
}
check() { # <what>
  if [ ! -f "$STATE/at-up" ]; then fail "$1: compose up never ran"; return; fi
  grep -qx '10-netavark-podman2.conf' "$STATE/at-up" && fail "$1: a gone bridge's file was still there at «up»" || ok "$1: a gone bridge's file is removed before «up»"
  grep -qx '10-netavark-podman1.conf' "$STATE/at-up" && grep -qx '99-someone.conf' "$STATE/at-up" &&
    ok "$1: an existing bridge's file and someone else's stay" || fail "$1: removed too much: $(tr '\n' ' ' <"$STATE/at-up")"
}

setup debian-13; with_docker; wrap_up_probe; stale
tonatiuh install --yes --firewall no >"$tmp/s" 2>&1 || { fail "install failed"; tail -5 "$tmp/s"; }
check "install"

rm -f "$STATE/at-up"; stale
sh "$ROOT/tonatiuh" recover >"$tmp/s" 2>&1 || { fail "recover failed"; tail -5 "$tmp/s"; }
check "recover"

# every «up» the CLI runs goes through it: the compose() wrapper, and the two that call $COMPOSE directly (install, rollback from 0.3)
direct=$(grep -nE '\$COMPOSE .* up( |$)' "$REPO/release/tonatiuh" | grep -v clear_stale_bridge_sysctl)
[ -z "$direct" ] && ok "every direct «\$COMPOSE … up» clears first" || fail "a direct «up» without the cleanup: $direct"
grep -qE '^compose\(\) \{ .*clear_stale_bridge_sysctl' "$REPO/release/tonatiuh" && ok "the compose() wrapper clears before «up»" || fail "compose() does not clear before «up»"
# the guide says it in both languages: restart through the unit (stop keeps the networks), and after a manual «down» bring it up with
# «tonatiuh recover» (or reboot: /run is cleared), with the reason
for d in docs/installation.md docs/es/instalacion.md; do
  sec=$(sed -n '/^## \(If something fails\|Si algo falla\)/,$p' "$REPO/$d")
  grep -q 'systemctl restart tonatiuh' <<<"$sec" && grep -q 'podman compose' <<<"$sec" && grep -q 'tonatiuh recover' <<<"$sec" &&
    grep -q '/run/sysctl.d' <<<"$sec" && ok "$d: the Podman down/up entry is in its troubleshooting" || fail "$d: no Podman down/up entry in its troubleshooting"
done
finish "stale netavark sysctl files"
