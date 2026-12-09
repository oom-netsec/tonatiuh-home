<!-- Thanks! You can write in English or Spanish. / ¡Gracias! Puedes escribir en inglés o en español. -->

## What and why

<!-- What does this change, and why? Link the issue: "Fixes #…" -->

## How it was tested

<!-- The test you added (it fails without the change) and which CI scripts you ran. -->

- [ ] `release/ci/backend.sh`
- [ ] `release/ci/frontend.sh`
- [ ] `release/ci/release.sh`

## Checklist

- [ ] Every change comes with a test that fails without it.
- [ ] `release/guardian/guardian.sh --arbol .` is clean: no real IP or MAC addresses, names, floor plans, keys or secrets (examples use `192.0.2.0/24` and `00:00:5E:00:53:xx`).
- [ ] User-facing text is in English and Spanish.
- [ ] If users see the change, the manuals are updated in `docs/` and `docs/es/`.
- [ ] If the API changed, `contrato/` changed first.
- [ ] Commit messages are in English.
