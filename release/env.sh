# shellcheck shell=bash
# Tonatiuh's build limits. Usage: source release/env.sh   (it touches no one else's cache or Go projects)
case "${HOME:-}" in /?*) ;; *) echo "env.sh: HOME is empty or odd; stopping" >&2; return 1;; esac
export TONATIUH_CACHE="$HOME/.cache/tonatiuh-producto"
export GOCACHE="$TONATIUH_CACHE/go" GOMODCACHE="$TONATIUH_CACHE/mod" GOTMPDIR="$TONATIUH_CACHE/tmp"
export GOFLAGS="-p=4 -trimpath" GOMAXPROCS=4 GOMEMLIMIT=2GiB GOTOOLCHAIN=go1.27.5   # pinned: fetched once from the Go proxy, its checksum verified by sumdb
# where it comes from and who checks it, whatever the caller's environment or «go env -w» file says (verification 0.4, VR6)
export GOENV=off GOPROXY=https://proxy.golang.org GOSUMDB=sum.golang.org
unset GONOSUMDB GONOSUMCHECK GONOPROXY GOPRIVATE GOINSECURE
export npm_config_cache="$TONATIUH_CACHE/npm" NODE_OPTIONS="--max-old-space-size=2048"
mkdir -p "$GOCACHE" "$GOMODCACHE" "$GOTMPDIR"
# go checks the toolchain against sumdb only when it downloads it; the unpacked copy is checked again here on every use, against
# its h1 hash (Go's dirhash of the toolchain zip, from sum.golang.org). Pinned for linux-amd64, the build machine's platform: on
# any other platform the unpacked copy is not re-checked. On a mismatch no go command runs (the toolchain name is made invalid)
tc=golang.org/toolchain@v0.0.1-go1.27.5.linux-amd64 tc_h1=h1:sPYjVmg/vHAi/rEghTfQ5CSKqd8QbAv6L5gH4KGPkms=
if [ -d "$GOMODCACHE/$tc" ] && ! python3 -I -c '
import base64, hashlib, os, sys
root, mod, want = sys.argv[1:4]
lines, bad = [], []
for d, _, files in os.walk(root):
    for f in files:
        p = os.path.join(d, f)
        data = open(p, "rb").read()
        if f == "go.mod":   # the zip holds each go.mod as _go.mod; go copies it back next to it on unpacking: not hashed, but the same
            bad += [p] if open(os.path.join(d, "_go.mod"), "rb").read() != data else []
            continue
        lines.append((mod + "/" + os.path.relpath(p, root), hashlib.sha256(data).hexdigest()))
got = "h1:" + base64.b64encode(hashlib.sha256("".join(f"{h}  {n}\n" for n, h in sorted(lines)).encode()).digest()).decode()
sys.exit(0 if got == want and not bad else f"env.sh: {root} is not the pinned toolchain ({got}): delete it and build again")' "$GOMODCACHE/$tc" "$tc" "$tc_h1"; then
  export GOTOOLCHAIN=go1.27.5-failed-its-check GOPROXY=off
  return 1
fi
unset tc tc_h1
