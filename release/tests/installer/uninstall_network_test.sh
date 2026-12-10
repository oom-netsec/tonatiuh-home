#!/bin/bash
# If Tonatiuh installed Docker and it holds nothing foreign, uninstalling leaves everything as before without asking for a reboot:
# the «docker» group (only if it did not exist), docker0 and the rules Docker added (iptables or nft). What is not Docker's is
# never touched, and if the engine stays, all of that stays with it.
source "$(dirname "$0")/common.sh"
echo "uninstall: docker group and network"
# fake iptables: a chain and its rules per table in $STATE/ipt-<table>, as «iptables -S» writes them. Deleting only by
# number («-D CHAIN N»): this tests that nobody interprets a rule's text again
fake_ipt() {
  fake iptables 't=filter; [ "$1" = -t ] && { t=$2; shift 2; }; f="$STATE/ipt-$t"
  case "$1" in
    -S) if [ -n "${2:-}" ]; then grep -E -- "^-(P|N) $2( |\$)|^-A $2 " "$f"; else cat "$f" 2>/dev/null; fi ;;
    -D) case "${3:-}" in ""|*[!0-9]*) echo "only by number in this test" >&2; exit 2;; esac
        awk -v c="-A $2 " -v n="$3" "index(\$0, c) == 1 && ++i == n { next } { print }" "$f" >"$f.n"; mv "$f.n" "$f" ;;
    -F) grep -v -- "^-A $2 " "$f" >"$f.n"; mv "$f.n" "$f" ;;
    -P) sed "s/^-P $2 .*/-P $2 $3/" "$f" >"$f.n"; mv "$f.n" "$f" ;;
    -X) grep -q -- "-j $2\( \|$\)" "$f" && { echo "iptables: Too many links." >&2; exit 1; }; grep -vxF -- "-N $2" "$f" >"$f.n"; mv "$f.n" "$f" ;;
    *) ;;
  esac; exit 0'
  # dockerd's: its chains (DOCKER, DOCKER-ISOLATION-STAGE-1, DOCKER-FORWARD), the jumps to them and its docker0 MASQUERADE.
  # The user's: DOCKER-USER (the chain Docker reserves for them) with its rule, and a rule of theirs in FORWARD that names docker0.
  # A comment with $(…) and quotes: if anyone evaluates it, it creates $STATE/evaluated.
  # before Docker: only the policies (FORWARD at $POL_BEFORE, ACCEPT if not given); Docker's part is added by apt when it installs docker.io
  printf '%s\n' '-P INPUT ACCEPT' "-P FORWARD ${POL_BEFORE:-ACCEPT}" '-P OUTPUT ACCEPT' >"$STATE/ipt-filter"
  printf '%s\n' '-P PREROUTING ACCEPT' '-P OUTPUT ACCEPT' '-P POSTROUTING ACCEPT' >"$STATE/ipt-nat"
  # what dockerd leaves: FORWARD at DROP, its chains, its jumps, its 3 docker0 ACCEPTs and its MASQUERADE; and 3 rules of the
  # user's that look like them (another comment, another interface, another target), which stay
  printf '%s\n' '-P INPUT ACCEPT' '-P FORWARD DROP' '-P OUTPUT ACCEPT' '-N DOCKER' '-N DOCKER-USER' '-N DOCKER-ISOLATION-STAGE-1' '-N DOCKER-FORWARD' \
    '-A FORWARD -o docker0 -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT' '-A FORWARD -i docker0 ! -o docker0 -j ACCEPT' '-A FORWARD -i docker0 -o docker0 -j ACCEPT' \
    '-A FORWARD -o docker0 -m conntrack --ctstate RELATED,ESTABLISHED -m comment --comment mine -j ACCEPT' '-A FORWARD -i docker1 ! -o docker1 -j ACCEPT' '-A FORWARD -i docker0 -o docker0 -j DROP' \
    '-A FORWARD -j DOCKER-USER' '-A FORWARD -j DOCKER-ISOLATION-STAGE-1' '-A FORWARD -o docker0 -j DOCKER' \
    "-A FORWARD -m comment --comment \"docker's \$(touch $STATE/evaluated) 'x'\" -j DOCKER-FORWARD" \
    '-A FORWARD -i br-foreign -j ACCEPT' "-A FORWARD -i docker0 -o eth0 -m comment --comment \"mía \$(touch $STATE/evaluated) \\\"q\\\"\" -j ACCEPT" \
    '-A DOCKER-USER -s 198.51.100.7/32 -j DROP' '-A DOCKER-USER -j RETURN' '-A DOCKER-ISOLATION-STAGE-1 -i docker0 ! -o docker0 -j DROP' \
    '-A DOCKER-FORWARD -o docker0 -j DOCKER' >"$STATE/ipt-filter.docker"
  printf '%s\n' '-P PREROUTING ACCEPT' '-P OUTPUT ACCEPT' '-P POSTROUTING ACCEPT' '-N DOCKER' '-A PREROUTING -m addrtype --dst-type LOCAL -j DOCKER' \
    '-A POSTROUTING -s 198.51.100.0/24 ! -o docker0 -j MASQUERADE' '-A POSTROUTING -s 192.0.2.0/24 -j MASQUERADE' >"$STATE/ipt-nat.docker"
  cp "$STATE/ipt-filter.docker" "$STATE/ipt-filter.before"
  fake ip 'case "$1 ${2:-} ${3:-}" in "link show "*) grep -qx "$3" "$STATE/links" 2>/dev/null;; "link delete "*) grep -vx "$3" "$STATE/links" >"$STATE/e2"; mv "$STATE/e2" "$STATE/links";; *) exit 1;; esac'
  printf '%s\n' docker0 eth0 >"$STATE/links"
}
fake_groupdel() { fake groupdel 'grep -v "^$1:" "$TONATIUH_SISTEMA/etc/group" >"$STATE/g2"; cat "$STATE/g2" >"$TONATIUH_SISTEMA/etc/group"'; }
# Debian 13 without an engine: apt installs Docker, whose package creates the group
with_new_engine() {
  setup debian-13; : >"$STATE/packages"; printf 'root:x:0:\nusers:x:100:\n' >"$SYS/etc/group"
  fake apt-get 'case "$1" in install) p=${*: -1}; echo "$p" >>"$STATE/packages"; [ "$p" = docker.io ] && { echo 27.3.1 >"$STATE/docker"; cp "$STATE/ipt-filter.docker" "$STATE/ipt-filter"; cp "$STATE/ipt-nat.docker" "$STATE/ipt-nat"; grep -q "^docker:" "$TONATIUH_SISTEMA/etc/group" || echo "docker:x:999:" >>"$TONATIUH_SISTEMA/etc/group"; };; purge) shift 2; for p in "$@"; do grep -vx "$p" "$STATE/packages" >"$STATE/p2"; mv "$STATE/p2" "$STATE/packages"; done;; esac; exit 0'
  fake sleep 'exit 0'; fake_groupdel; fake_ipt
}
uninstall() { echo "borrar datos" >"$TONATIUH_TTY"; tonatiuh desinstalar --si --borrar-datos >"$tmp/d" 2>&1 || fail "uninstall failed: $(sed -n '$p' "$tmp/d")"; }

with_new_engine
tonatiuh instalar --si --instalar-motor --cortafuegos no >"$tmp/s" 2>&1 || fail "install: $(sed -n '$p' "$tmp/s")"
grep -q '"type": "group", "value": "docker"' "$ROOT/install.json" && ok "the docker group that did not exist is recorded" || fail "group not recorded"
cp "$ROOT/install.json" "$tmp/manifest"
uninstall
! grep -q '^docker:' "$SYS/etc/group" && grep -q '^users:' "$SYS/etc/group" && ok "the docker group goes; the others stay" || fail "groups: $(cat "$SYS/etc/group" | tr '\n' ' ')"
[ "$(cat "$STATE/links")" = eth0 ] && ok "docker0 goes; eth0 stays" || fail "links: $(cat "$STATE/links" | tr '\n' ' ')"
without_user() { grep -v -e DOCKER-USER "$@"; }
if without_user "$STATE/ipt-filter" "$STATE/ipt-nat" | grep -qE 'DOCKER|! -o docker0 -j MASQUERADE'; then fail "dockerd rules are left: $(without_user -h "$STATE/ipt-filter" "$STATE/ipt-nat" | grep -E 'DOCKER|MASQUERADE' | tr '\n' ' ')"; else ok "without dockerd's chains, its jumps or its MASQUERADE"; fi
[ "$(grep DOCKER-USER "$STATE/ipt-filter")" = "$(grep DOCKER-USER "$STATE/ipt-filter.before")" ] && ok "DOCKER-USER (the user's) stays intact, with its rule and its jump" || fail "touched DOCKER-USER: $(grep DOCKER-USER "$STATE/ipt-filter" | tr '\n' ' ')"
grep -qF -- '-A FORWARD -i docker0 -o eth0 -m comment --comment "mía' "$STATE/ipt-filter" && ok "a user's rule that names docker0 stays" || fail "removed the user's rule with docker0"
[ ! -e "$STATE/evaluated" ] && ok "the rules' text is never evaluated (a comment with \$(…) and quotes)" || fail "a rule's text was evaluated"
grep -qxF -- '-A FORWARD -i br-foreign -j ACCEPT' "$STATE/ipt-filter" && grep -qxF -- '-A POSTROUTING -s 192.0.2.0/24 -j MASQUERADE' "$STATE/ipt-nat" &&
  grep -qxF -- '-P INPUT ACCEPT' "$STATE/ipt-filter" && ok "foreign rules and the other policies stay" || fail "touched foreign rules"
! grep -qE -- '^-A FORWARD (-o docker0 -m conntrack --ctstate RELATED,ESTABLISHED|-i docker0 ! -o docker0|-i docker0 -o docker0) -j ACCEPT$' "$STATE/ipt-filter" &&
  ok "dockerd's exact 3 ACCEPTs for docker0 go" || fail "dockerd ACCEPTs are left: $(grep -E 'docker0.*-j ACCEPT$' "$STATE/ipt-filter" | tr '\n' ' ')"
for x in '-A FORWARD -o docker0 -m conntrack --ctstate RELATED,ESTABLISHED -m comment --comment mine -j ACCEPT' '-A FORWARD -i docker1 ! -o docker1 -j ACCEPT' '-A FORWARD -i docker0 -o docker0 -j DROP'; do
  grep -qxF -- "$x" "$STATE/ipt-filter" && ok "similar but the user's, it stays: ${x#-A FORWARD }" || fail "removed a user's rule: $x"
done
grep -q '"type": "policy", "value": "iptables:FORWARD:ACCEPT"' "$tmp/manifest" && ok "the FORWARD policy from before the engine is recorded" || fail "policy not recorded"
grep -qxF -- '-P FORWARD ACCEPT' "$STATE/ipt-filter" && ok "FORWARD goes back to ACCEPT, as it was before Docker" || fail "FORWARD: $(grep '^-P FORWARD' "$STATE/ipt-filter")"
! grep -q 'reinici' "$tmp/d" && ok "does not ask for a reboot" || fail "asks for a reboot: $(grep reinici "$tmp/d")"

# DOCKER-USER with only the «-j RETURN» Docker adds: it is Docker's, it goes with its jump
with_new_engine; grep -v -- '-A DOCKER-USER -s ' "$STATE/ipt-filter.docker" >"$STATE/f"; mv "$STATE/f" "$STATE/ipt-filter.docker"
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1; uninstall
! grep -q DOCKER-USER "$STATE/ipt-filter" && ok "DOCKER-USER with only -j RETURN goes, with its jump" || fail "DOCKER-USER is left: $(grep DOCKER-USER "$STATE/ipt-filter" | tr '\n' ' ')"
# FORWARD was already at DROP before Docker (the user set it): it stays at DROP
POL_BEFORE=DROP; with_new_engine; POL_BEFORE=
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1; uninstall
grep -qxF -- '-P FORWARD DROP' "$STATE/ipt-filter" && ok "FORWARD that was already at DROP stays at DROP" || fail "changed the user's policy: $(grep '^-P FORWARD' "$STATE/ipt-filter")"
# the user changed it after installing (to ACCEPT and then as they like): if it is not at DROP today, it is not touched
with_new_engine
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1
sed -i 's/^-P FORWARD .*/-P FORWARD ACCEPT/' "$STATE/ipt-filter"; : >"$LOG"; uninstall
! grep -q '^iptables -P' "$LOG" && ok "if it is not at DROP today, the policy is not touched" || fail "touched the policy: $(grep '^iptables -P' "$LOG")"

# the group already existed: neither recorded nor removed
with_new_engine; echo "docker:x:500:someone" >>"$SYS/etc/group"
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1
! grep -q '"type": "group"' "$ROOT/install.json" && ok "the group that was already there is not recorded" || fail "recorded a foreign group"
uninstall
grep -qx 'docker:x:500:someone' "$SYS/etc/group" && ok "the group that was already there stays" || fail "removed a foreign group"

# the engine holds something foreign: it stays, and with it its group, docker0 and its rules
with_new_engine
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1
network_before=$(cat "$STATE/links" "$STATE/ipt-filter" "$STATE/ipt-nat")
fake docker 'case "$1 ${2:-}" in "version "*) cat "$STATE/docker";; "compose version") echo v2;; "ps -a"*) case "$*" in *label*) ;; *) echo foreign1;; esac;; esac; exit 0'
tonatiuh desinstalar --si >"$tmp/d" 2>&1 || fail "uninstall failed: $(sed -n '$p' "$tmp/d")"   # without --borrar-datos: the engine stays recorded
grep -q '^docker:' "$SYS/etc/group" && [ "$(cat "$STATE/links" "$STATE/ipt-filter" "$STATE/ipt-nat")" = "$network_before" ] &&
  ok "engine with something foreign: group, docker0 and rules stay" || fail "touched what belongs to the engine that stays"
grep -q '"type": "group", "value": "docker"' "$ROOT/install.json" && ok "the group stays recorded with the engine" || fail "the group was lost from the manifest"
finish "uninstall: docker group and network"
