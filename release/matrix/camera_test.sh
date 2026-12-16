#!/bin/bash
# camera.sh (the camera cell's step, sourced by cell.sh): it parses, records exactly one step, goes through cell.sh's helpers and
# never redefines them, pins the edge's certificate for the probe instead of skipping its check, and webrtc-probe's own test passes.
set -u
here=$(cd "$(dirname "$0")" && pwd); failures=0
c=$here/camera.sh
check() { # <what> <command…>
  local what=$1; shift
  if "$@"; then echo "  ✓ $what"; else echo "  ✗ $what"; failures=1; fi
}
code() { grep -v '^[[:space:]]*#' "$c"; }   # without whole-line comments
check "camera.sh exists and parses" bash -n "$c"
check "exactly one ok step (it takes «On your network»'s place among the cell's 7)" test "$(code | grep -cE '(^|[;&|{(]|then|do|else)[[:space:]]*ok ')" = 1
helpers=$(sed -nE 's/^([a-z_]+)\(\) *\{.*/\1/p' "$here/cell.sh")
check "cell.sh's helpers found (ok, fail, api, web, wait_for)" test "$(grep -cxE 'ok|fail|api|web|wait_for' <<<"$helpers")" = 5
redefined=$(code | sed -nE 's/^[[:space:]]*([a-z_]+)\(\).*/\1/p' | grep -xF "$helpers")
check "camera.sh redefines none of cell.sh's helpers${redefined:+: $redefined}" test -z "$redefined"
check "the API goes through cell.sh's api/web, never curl of its own" bash -c '! grep -v "^[[:space:]]*#" "$1" | grep -qw curl' _ "$c"
check "a failure goes through fail" bash -c 'grep -v "^[[:space:]]*#" "$1" | grep -q "|| fail "' _ "$c"
check "the stream check reads the SDP (DESCRIBE), never ffprobe: Fedora's ffmpeg-free decodes H.264 only through openh264, which fails on it" \
  bash -c '! grep -v "^[[:space:]]*#" "$1" | grep -qw ffprobe && grep -v "^[[:space:]]*#" "$1" | grep "^stream_up()" | grep "DESCRIBE" | grep -qF "H264/"' _ "$c"
probe=$(code | grep 'webrtc-probe -')
check "the probe is called with a pinned fingerprint" grep -q -- '-fingerprint ' <<<"$probe"
check "the probe call never skips TLS verification" bash -c '! grep -qE -- "(^|[[:space:]])(-k|--insecure)([[:space:]]|$)|InsecureSkipVerify|-insecure" <<<"$1"' _ "$probe"
check "the probe's evidence goes into the ok step" bash -c 'grep -v "^[[:space:]]*#" "$1" | grep -E "^[[:space:]]*ok " | grep -q "probe"' _ "$c"
check "webrtc-probe's go test (a loopback pion peer over an in-process WebSocket)" bash -c 'source "$1/../env.sh" && cd "$1/../tools/webrtc-probe" && test -z "$(gofmt -l .)" && go vet ./... && go test -count=1 ./... >/dev/null' _ "$here"
# verification 0.5c: a mirror that fails once (Cisco's openh264 for Fedora) is not the camera cell's failure: ffmpeg's install is tried
# up to 3 times, the package metadata refreshed in between, all of it in ffmpeg.log
check "ffmpeg's install is tried up to 3 times, refreshing the metadata in between" bash -c 'code=$(grep -v "^[[:space:]]*#" "$1")
  grep -A4 "for attempt in 1 2 3; do" <<<"$code" | grep -q "ffmpeg.log" && grep -q "dnf clean metadata" <<<"$code" && grep -q "ffmpeg_ok" <<<"$code"' _ "$c"
exit "$failures"
