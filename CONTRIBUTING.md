# Contributing to Tonatiuh

[Español](CONTRIBUTING.es.md)

Thanks for helping! Bug reports, fixes, translations, docs and device connectors are all welcome. For anything big (a new screen, a new connector, a change to the API), please open an issue first so we can agree on the approach before you spend time on it.

Security problems are the exception: never in a public issue. See [SECURITY.md](SECURITY.md).

## The layout

| Folder | What lives there |
|---|---|
| `contrato/` | The OpenAPI contract: the single source of truth for the API |
| `backend/` | Go services (the core, the discoverer, the collector, the executor…) |
| `frontend/` | The SvelteKit web app, its simulator and its browser tests |
| `release/` | Container images, the installer and `tonatiuh` command (POSIX `sh`), the SD image, the test matrix and the laptop CI |
| `docs/` | The manuals, in English, with the Spanish ones in `docs/es/` |

**Internal identifiers are still in Spanish** (functions, variables, folders, scripts such as `construir.sh` or `ensayar.sh`), and so are many older comments. Renaming them to English is planned for 0.4. Until then, keep the names the surrounding code uses; new comments, docs and commit messages are in English.

## What you need

- Go (the version in `backend/go.mod`) and gcc (the Go tests run with `-race`)
- Node.js 22 or later
- Python 3 and Bash
- Podman, only to build the container images and the release package

The scripts keep their caches in `~/.cache/tonatiuh-producto` and install nothing globally. Pinned tools (shellcheck, gitleaks, syft) are downloaded there by `release/herramientas/traer.sh`, which checks each one against its SHA-256.

## Build and run

```bash
cd frontend && npm ci && npm run simular   # the simulator: the web app with sample data, no devices needed
```

```bash
cd frontend && npm run dev                 # the web app in development mode
```

```bash
release/construir.sh                       # the release package (container images for amd64 and arm64) in release/salida/
```

## Tests

There is no hosted CI: the CI runs on a laptop, with the scripts in `release/ci/`. Run the part you touched before opening a pull request:

```bash
release/ci/backend.sh    # gofmt, go vet, the tests with -race, govulncheck and the generated code against the contract
```

```bash
release/ci/frontend.sh   # npm audit, lint, types, unit tests, the build and its size budget
```

```bash
release/ci/release.sh    # shellcheck, the installer and CLI tests, and everything in release/ that needs no containers or VMs
```

`release/ci/todo.sh` runs all of them on a clean clone of the current commit. The maintainers also run `release/ensayar.sh` before every release: it builds the package twice (it must be byte-for-byte reproducible) and installs, uses, reboots and uninstalls it on every Linux distribution in the README table, in VMs. You don't need to run that.

Every change comes with a test that fails without it. If you fix a bug, add the test that would have caught it.

## The guardian and gitleaks

Tonatiuh runs in people's homes, so nothing personal may reach this repository: no real IP or MAC addresses, network names, people's or devices' names, floor plans, keys or certificates. `release/guardian/guardian.sh` looks for exactly that, and runs [gitleaks](https://github.com/gitleaks/gitleaks) (the version pinned in `release/herramientas/traer.sh`) for secrets:

```bash
release/guardian/guardian.sh --arbol .
```

In examples, tests and docs, use only the documentation addresses (`192.0.2.0/24`, `198.51.100.0/24`, `203.0.113.0/24`) and MACs (`00:00:5E:00:53:xx`). If a test really needs a private address, add it for that one file in `release/guardian/permitidos.txt` and say why in the pull request.

The guardian also checks every commit of a pull request: the author and committer names and emails, and the message, must not contain an AI assistant's signature (no co-author trailers from one either) or anything from a private list of personal data the maintainers keep. Your own name and email are fine.

The git hooks in `.githooks/` (pre-commit, commit-msg, pre-merge-commit and pre-push) run the guardian on every commit, merge and push. They are set up for the maintainers' machines (they need that private list and require the maintainers' identity for commits made there), so you don't need to enable them. Running the guardian by hand as above is enough; the maintainers run the full CI with the hooks when they merge, and your commits keep your authorship.

## Commits and pull requests

- Commit messages in English: a short summary line, then the why if it isn't obvious.
- Use whatever author name and email you like; GitHub's `noreply` address works. Your commits are merged with your authorship. A Developer Certificate of Origin sign-off is **not** required.
- One topic per pull request, with its tests and, if it changes what users see, the manuals in both languages (`docs/` and `docs/es/`).
- User-facing text has an English and a Spanish version: the web app's dictionaries in `frontend/`, and `t "<es>" "<en>"` in the installer and the `tonatiuh` command.
- If you change the API, change `contrato/` first; the backend and the frontend are generated from it and checked against it.

By contributing you agree that your contribution is licensed under the project's [Apache License 2.0](LICENSE).

Please follow our [Code of Conduct](CODE_OF_CONDUCT.md).
