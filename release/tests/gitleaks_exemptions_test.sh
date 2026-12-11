#!/bin/bash
# .gitleaks.toml skips findings only where the thing it was written for still exists: the api.gen.go exemption is for the
# compressed contract (swaggerSpec); with the contract embedded as plain YAML (verification 0.4, VN2) it would only hide a real key.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd)
echo "gitleaks exemptions"
if grep -q 'api\\.gen\\.go' "$R/.gitleaks.toml" && ! grep -q swaggerSpec "$R/backend/internal/api/api.gen.go"; then
  echo "  ✗ .gitleaks.toml exempts api.gen.go, which no longer has the compressed contract"; exit 1
fi
echo "  ✓ no exemption outlives what it was for"
