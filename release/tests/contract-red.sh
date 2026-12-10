#!/bin/bash
# Shows that the «contract» job turns red: breaks a copy of the contract in three ways and requires npm test to fail each time.
# CONTRACT_ROOT: take contract/ from another checkout's root instead of this repository's tracked files.
set -euo pipefail
cd "$(dirname "$(readlink -f "$0")")/../.."
T=$(mktemp -d); trap 'rm -rf "${T:?}"' EXIT
git ls-files -z docs release/contract legado | xargs -0 cp --parents -t "$T"
if [ -n "${CONTRACT_ROOT:-}" ]; then cp -r "$CONTRACT_ROOT/contract" "$T/"; else git ls-files -z contract | xargs -0 cp --parents -t "$T"; fi
ln -s "$PWD/release/contract/node_modules" "$T/release/contract/node_modules"
run_tests() { (cd "$T/release/contract" && env -u CONTRACT_ROOT npm test >"$T/output" 2>&1); }   # always the copy
run_tests || { echo "the unchanged copy should have passed"; tail -30 "$T/output"; exit 1; }
break_it() { # name, file, python program that gets the text in s
  cp "$T/$2" "$T/good"
  python3 -I -c "import sys;p=sys.argv[1];s=open(p).read();o=s;$3;assert s!=o,'nothing changed';open(p,'w').write(s)" "$T/$2"
  if run_tests; then echo "  ✗ $1: passed and should not have"; exit 1; fi
  grep -q '^✖\|not ok\|AssertionError' "$T/output" || { echo "  ✗ $1: failed for another reason"; tail -20 "$T/output"; exit 1; }
  cp "$T/good" "$T/$2"; echo "  ✓ red: $1"
}
# keep_green: a change the contract may make without touching the checks (a new connector's source must not turn integration red)
keep_green() { # name, file, python program
  cp "$T/$2" "$T/good"
  python3 -I -c "import sys;p=sys.argv[1];s=open(p).read();o=s;$3;assert s!=o,'nothing changed';open(p,'w').write(s)" "$T/$2"
  run_tests || { echo "  ✗ $1: went red and should not have"; tail -20 "$T/output"; exit 1; }
  cp "$T/good" "$T/$2"; echo "  ✓ green: $1"
}
keep_green "a connector fills a new source" contract/connectors.yaml "import re;s=re.sub(r'sources: \\[syslog\\]','sources: [syslog, syslog-extra]',s,count=1)"
break_it "a source text for a source no connector fills" contract/texts/en.yaml "s=s.replace('source.probes.gateway:','source.nothere.gateway:',1)"
break_it "operation without x-roles" contract/openapi.yaml "s=s.replace('      x-roles:\n      - admin\n','',1)"
break_it "action without PIN" contract/openapi.yaml "s=s.replace('x-pin: true','x-pin: false',1)"
break_it "example that does not match its schema" contract/examples/live.json "s='{\"ok\": \"maybe\"}'"
