#!/bin/bash
# Shows that the «contract» job turns red: breaks a copy of the contract in three ways and requires npm test to fail each time.
set -euo pipefail
cd "$(dirname "$(readlink -f "$0")")/../.."
T=$(mktemp -d); trap 'rm -rf "${T:?}"' EXIT
git ls-files -z contrato docs release/contract legado | xargs -0 cp --parents -t "$T"
ln -s "$PWD/release/contract/node_modules" "$T/release/contract/node_modules"
run_tests() { (cd "$T/release/contract" && npm test >"$T/output" 2>&1); }
run_tests || { echo "the unchanged copy should have passed"; tail -30 "$T/output"; exit 1; }
break_it() { # name, file, python program that gets the text in s
  cp "$T/$2" "$T/good"
  python3 -I -c "import sys;p=sys.argv[1];s=open(p).read();o=s;$3;assert s!=o,'nothing changed';open(p,'w').write(s)" "$T/$2"
  if run_tests; then echo "  ✗ $1: passed and should not have"; exit 1; fi
  grep -q '^✖\|not ok\|AssertionError' "$T/output" || { echo "  ✗ $1: failed for another reason"; tail -20 "$T/output"; exit 1; }
  cp "$T/good" "$T/$2"; echo "  ✓ red: $1"
}
break_it "operation without x-roles" contrato/openapi.yaml "s=s.replace('      x-roles:\n      - admin\n','',1)"
break_it "action without PIN" contrato/openapi.yaml "s=s.replace('x-pin: true','x-pin: false',1)"
break_it "example that does not match its schema" contrato/ejemplos/viva.json "s='{\"ok\": \"quizá\"}'"
