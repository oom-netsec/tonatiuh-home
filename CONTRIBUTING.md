# Contributing to Tonatiuh

[Español](CONTRIBUTING.es.md)

Thanks for helping! Bug reports, fixes, translations, docs and device connectors are all welcome. For anything big (a new screen, a new connector, a change to the API), please open an issue first so we can agree on the approach before you spend time on it.

Security problems are the exception: never in a public issue. See [SECURITY.md](SECURITY.md).

## The layout

| Folder | What lives there |
|---|---|
| `contract/` | The OpenAPI contract: the single source of truth for the API |
| `backend/` | Go services (the core, the discoverer, the collector, the executor…) |
| `frontend/` | The SvelteKit web app, its simulator and its browser tests |
| `release/` | Container images, the installer and `tonatiuh` command (POSIX `sh`), the SD image, the test matrix and the laptop CI |
| `docs/` | The manuals, in English, with the Spanish ones in `docs/es/` |

**Everything is in English since 0.4**: identifiers, the API, the contract, the configuration and the scripts (`release/build.sh`, `release/rehearse.sh`…). [docs/glossary.md](docs/glossary.md) maps every 0.3 Spanish name to its English one; use it when you meet an old name in an issue or a 0.3 install. Some older comments may still be in Spanish: translate them when you touch that code. Comments, docs and commit messages are in English.

## What you need

- Go (the version in `backend/go.mod`) and gcc (the Go tests run with `-race`)
- Node.js 22 or later
- Linux with the GNU tools, Python 3 and Bash (on macOS, run the scripts in a Linux VM or container)
- Podman, only to build the container images and the release package

The scripts keep their caches in `~/.cache/tonatiuh-producto` and install nothing globally. Pinned tools (shellcheck, gitleaks, syft) are downloaded there by `release/tools/fetch.sh`, which checks each one against its SHA-256. Those downloads are for Linux x86-64; on any other platform (arm64, for example) `fetch.sh` uses the copy on your `PATH` if it is that exact version, and otherwise tells you which version to install.

## Build and run

```bash
cd frontend && npm ci && npm run simulate  # the simulator: the web app with sample data, no devices needed
```

```bash
cd frontend && npm run dev                 # the web app in development mode
```

```bash
release/build.sh                       # the release package (container images for amd64 and arm64) in release/output/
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

`release/ci/all.sh` is for maintainers: it runs all of the above plus the guardian over the history with a private list of personal data, on a clean clone, and stops at once without that list or without the hooks. You don't need it; the three scripts above and the guardian (below) are the contributor's CI. The maintainers also run `release/rehearse.sh` before every release: it builds the package twice (it must be byte-for-byte reproducible) and installs, uses, reboots and uninstalls it on every Linux distribution in the README table, in VMs. You don't need to run that.

Every change comes with a test that fails without it. If you fix a bug, add the test that would have caught it.

### Release procedure (maintainers)

Four things never live in the repository; each maintainer keeps them outside it:

- `TONATIUH_BLOCKLIST`: the file with the personal data the guardian looks for.
- `TONATIUH_REPO_URL`: the public repository's URL, ending in `/` (kept as `repo-url.txt` next to the blocklist). `build.sh` links it into the binaries; the core derives its guide links (`docsBase`) and its "Report a device" link from it. A release build needs it, `rehearse.sh` stops without it, and `build.sh` refuses a malformed one. Dev and CI builds go without it: those links are just absent. The guardian allows exactly that URL, and its Pages site (`https://<owner>.github.io/<repository>/`), in any file, with a path after them; the owner's handle anywhere else stays red, and without the variable the guardian says so.

- `TONATIUH_FROM`: the sealed `tonatiuh-0.3.1.tar.gz` (its sum is pinned in `release/matrix/from-0.3.1.sha256`), which the matrix's update cells update from.
- `TONATIUH_FROM_04`: the published `tonatiuh-0.4.0.tar.gz` (its sum is pinned in `release/matrix/from-0.4.0.sha256`), which the matrix's `update04` cells update from.
- `TONATIUH_FROM_02`: `tonatiuh-0.2.0.tar.gz` built from tag `v0.2.0` with its own `release/construir.sh` (a test fixture, never published: that Release's asset was withdrawn; its sum is pinned in `release/matrix/from-0.2.0.sha256`), which the matrix's `getupdate02` cells begin with.

In order, with the five exported (`export TONATIUH_REPO_URL="$(cat <private folder>/repo-url.txt)"`), on a committed tree and with passwordless `sudo` (the SD image is built and checked through loop devices):

1. `release/rehearse.sh`: on a clean clone of the commit, the CI, two builds that must be identical, the matrix, then the SD image from that package (`release/sd-image/build.sh`), its check (`release/sd-image/check.sh`) and both offline cells (`release/sd-image/offline-test.sh`, on a network with a router and with `--no-router`). Only if everything is green does it leave the seal `release/output/rehearsed-<commit>` (it names the package, the image, both offline cells and the matrix's results) and, next to it, the tested package, the image, the image's engine package list (`.engine.txt`), their `.sha256` files, `get.sh` and the matrix's results (`result-<x.y>.md`).
2. `release/assemble.sh release/output <new folder>`: the Release's assets in one folder: the package and the image with their `.sha256`, the `.engine.txt`, `get.sh`, the release public key and one `SHA256SUMS` over the package, the image and `get.sh`. It refuses a package or an image the seal does not name, a seal without both offline cells green, or matrix results other than the ones the seal names, and it prints the signing command.
3. The owner signs with that command: `release/sign.sh <release private key> <folder>/tonatiuh-<version>.tar.gz <folder>/tonatiuh-<version>-raspberrypi-arm64.img.xz <folder>/get.sh <folder>/SHA256SUMS`, which leaves a `.sig` next to each one.
4. The docs site, before the Release: `npm ci` in `release/docs-site`, then `node release/docs-site/site.mjs <out> <version> "$TONATIUH_REPO_URL"` and `release/docs-site/publish.sh <out> <gh-pages checkout> <version>`. It runs the guardian with the blocklist over the built site first, then puts `v<version>/` in the checkout and commits; it prints the push command, and pushing is the owner's. Once pushed, fetch `https://<owner>.github.io/<repository>/v<version>/index.html` and `user.html`: this version's Help and device guides link there, so the site must answer before anyone can install it.
5. Every file in that folder, the `.sig` files included, goes up to the GitHub Release `v<version>`: `get.sh` downloads `SHA256SUMS` and `SHA256SUMS.sig` from it, and without them it installs nothing.

The URL is the one string from the blocklist allowed in what is published, and only exactly: in binaries, where `clean.sh` and the guardian cut out that exact string (case and all) before looking, and in the docs site, whose pages link to the repository, where `publish.sh` cuts it out of every file before the guardian reads them. Anything else from the list is still red, and in the repository's own text the URL is never allowed.

## The guardian and gitleaks

Tonatiuh runs in people's homes, so nothing personal may reach this repository: no real IP or MAC addresses, network names, people's or devices' names, floor plans, keys or certificates. `release/guardian/guardian.sh` looks for exactly that, and runs [gitleaks](https://github.com/gitleaks/gitleaks) (the version pinned in `release/tools/fetch.sh`) for secrets:

```bash
release/guardian/guardian.sh --tree .
```

In examples, tests and docs, use only the documentation addresses (`192.0.2.0/24`, `198.51.100.0/24`, `203.0.113.0/24`) and MACs (`00:00:5E:00:53:xx`). If a test really needs a private address, add it for that one file in `release/guardian/allowlist.txt` (`network-file`, always with its `/prefix`) and say why in the pull request.

A screenshot (PNG) may carry only the image itself: the chunks IHDR, PLTE, tRNS, IDAT, IEND, gAMA, cHRM, sRGB and pHYs, and nothing after the image. Text, dates, colour profiles and anything else are refused, and the guardian names the chunk (`png-chunk:tIME`): save the image again without metadata.

The allowlist never authorises itself. A commit is judged only by the rules both it and its parent already had, so a rule takes effect from the next commit on: add the rule first, then the file it covers. Every change to `allowlist.txt` (or to `release/guardian/allowlist-baseline`) needs a line `Allowlist-change: <reason>` in its commit message, so the maintainer sees it. History before the baseline (the commit that first added `allowlist-baseline`, pinned there by its hash) was reviewed under the earlier rule and is judged by it. A commit that comes neither after the baseline nor from that reviewed history, such as a branch started before the baseline and later merged with `main`, is rejected (`off-baseline`): rebase your branch onto `main`. The maintainers can pin a team branch of that kind as `accepted <hash>` in `allowlist-baseline` (with its `Allowlist-change:` line): it is no longer rejected, and everything it reaches is still judged by the current rules. A merge is judged by the rules of the branch receiving it, so a merge that brings in a rule together with the file it covers is rejected: fast-forward to a branch that already has the rule, or bring the rule in its own commit first.

The guardian also checks every commit of a pull request. Your own name and email are fine; when the guardian rejects something, it names the rule, never what matched:

| Rule | What it means |
|---|---|
| `identity-ai` | the author or committer is an AI assistant (its name, its vendor's noreply address, or its bot account) |
| `identity-blocklist` | a word or field of the name or email is on the maintainers' private list of personal data |
| `identity-ip`, `identity-mac` | the email carries a private IP or a MAC address (often a machine-generated `user@host` address: set `user.email`) |
| `ai`, or `message:…` with `blocklist`, `private-ip` or `mac` | the same in the commit message; an assistant's co-author trailer counts too |

What the guardian deliberately does not read: a private 10.x network written as three bare numbers (`10.a.b`), because that is exactly how versions are written (`10.6.109`, macOS `10.15.7`) and the tree is full of them; with `*` or a prefix (`10.a.b.*`, `10.a.b/24`) it is caught.

If you think a rejection is wrong, say so in the pull request; the maintainers can check it without you telling them anything private.

The git hooks in `.githooks/` (pre-commit, commit-msg, pre-merge-commit and pre-push) run the guardian on every commit, merge and push. They are for the maintainers' machines (they need that private list and require the maintainers' identity for every commit made there), so don't enable them. Running the guardian by hand as above is enough.

## Commits and pull requests

- Commit messages in English: a short summary line, then the why if it isn't obvious.
- Use whatever author name and email you like; GitHub's `noreply` address works. A Developer Certificate of Origin sign-off is **not** required.
- Contributions arrive only as pull requests, and a maintainer merges them locally, keeping your authorship (never with GitHub's buttons, which run nothing). Merge commits are off in the repository.
- One topic per pull request, with its tests and, if it changes what users see, the manuals in both languages (`docs/` and `docs/es/`).
- User-facing text has an English and a Spanish version: the web app's dictionaries in `frontend/`, and `t "<es>" "<en>"` in the installer and the `tonatiuh` command.
- If you change the API, change `contract/` first; the backend and the frontend are generated from it and checked against it.

## For maintainers

- Turn the hooks on (`git config core.hooksPath .githooks`) and export `TONATIUH_BLOCKLIST` and `TONATIUH_REPO_URL` for every commit, merge and push (the READMEs link to the repository and its docs site).
- Commit with `TZ=UTC` (for example `export TZ=UTC` in the shell you commit from): git records your machine's UTC offset in every commit's dates, and that offset is your time zone. pre-commit and pre-push refuse any other offset on commits made on your machine.
- Every commit made on your machine must have the maintainer identity as both author and committer: pre-commit checks it, and pre-push checks it again for anything that skipped pre-commit (`--no-verify`, cherry-pick, rebase, `am`).
- Never merge a pull request with GitHub's *merge*, *rebase* or *squash* buttons: they run no guardian, and the CI lives on your laptop. Merge locally: `git fetch origin pull/N/head:refs/pull/N/head`, run `release/guardian/guardian.sh --blocklist "$TONATIUH_BLOCKLIST" --range main..refs/pull/N/head`, fast-forward `main` to it (`git merge --ff-only refs/pull/N/head`; if it is not on top of `main`, ask the contributor to rebase it: rebasing it yourself makes new commits that are not the pull request's), run `release/ci/all.sh`, and push. pre-push exempts an outside identity only for commits `origin` itself holds as that pull request, so the contributor's commits go through the guardian with their authorship and are not taken for yours. Never re-commit a contributor's change under your identity, nor yours under theirs.

By contributing you agree that your contribution is licensed under the project's [Apache License 2.0](LICENSE).

Please follow our [Code of Conduct](CODE_OF_CONDUCT.md).
