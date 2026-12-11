# Matrix 0.4

The full matrix (every VM, `pi-real` and `pi-real-lectura`) runs with the closing rehearsal, which writes its seal here. Until
then, the seal's four new cells (audit 0.4, R9) and the laptop CI, as run on the way.

## The four new cells

Package `tonatiuh-0.4.0.tar.gz` built with `release/build.sh --arch amd64` from integration 0704a87 (`release/version` 0.4.0); the
update cells start from the sealed 0.3.1 package, checked against `from-0.3.1.sha256`. Each cell runs its seven steps with
evidence and stops at the first failure; all four green, one after another, on 2026-12-11.

| Cell | Result | Duration | Evidence |
|---|---|---|---|
| update:debian13-amd64 | green | 11 min | 0.3.1 with data (account, device with an agent v1, camera with its password, diagram «principal» with 2 nodes and a group, a panel, an «other» backup); a first update with a broken connector file failed and went back to 0.3.1 (home page, /viva, login, device) naming its `…-failed-…` copy; then `tonatiuh actualizar` handed over to 0.4.0 on docker 26.1.5; after it: login, wizard closed, device and agent kept, diagram «main» with its nodes and group, camera password in `store/` as `{user, password}`, panel shows `net.download`, backup listed and downloaded intact, agent v1 heard; «En tu red» 3 of 3; reboot; uninstall: 76 manifest items, none left, no docker0 or Docker rules, FORWARD at ACCEPT as before |
| update:fedora45-amd64 | green | 7 min | The same on podman 6.1.3; uninstall: 69 manifest items, none left |
| camera:debian13-amd64 | green | 5 min | Install on docker 26.1.5; first run claimed; a simulated RTSP camera (ffmpeg testsrc, libx264) enrolled and watched through the edge: ICE connected, DTLS, 446 H.264 RTP packets; reboot; uninstall clean |
| camera:fedora45-amd64 | green | 3 min | The same on podman 6.1.3 (libopenh264): ICE connected, DTLS, 171 H.264 RTP packets; reboot; uninstall clean |

The update cell on fedora45 had a flake before 62cb6ad (netavark's leftover `/run/sysctl.d` files gave the edge's bridge an internal
network's `forwarding = 0` after a down/up); since that fix it went green three times in a row and again here.

## The laptop CI (all.sh)

Run on the history as it will be pushed: `release/tools/rewrite-history.sh` (range `origin/main..integracion-0.4`, the scrub list
kept outside the repo) makes a new repository whose tip has exactly the integration commit's tree, and all.sh runs there with the
maintainer's blocklist. Before the rewrite, `guardian.sh --range HEAD` on integration has one finding, `71153db` (a MAC in a test,
since changed to the documentation range in 9f63afb), which the rewrite's scrub list removes.

| Integration | Tree | Result |
|---|---|---|
| 0704a87 | 71ab6aa | Green up to release.sh: guardian over the history (419 s) and the tree, contract, backend (752 s), frontend, the whole Playwright suite (548 s); release.sh: every check green except `caddy: GO-2026-6810`, 6811, 6812, 6813 |
| 6dadeaa | 0b29d77 | The same (guardian 424 s, backend 753 s, Playwright 553 s): every step and check green except the same four caddy advisories |

The caddy advisories wait on the owner's decision; nothing else is red. secrets.sh comes after release.sh, so all.sh does not reach it
while caddy is red: run on its own over the branch to publish, after the rewrite, it is green (each commit with its parent's
gitleaks exemptions).

## What the guardian leaves out, and why

Every form the verification listed (VR8) is read now, with one exception that cannot be read without false positives: a private
10.x network written as three bare numbers (`10.a.b`). It looks exactly like a version, and the tree has many (UniFi `10.6.109`,
macOS `10.15.7`); with `*` or a /prefix it is caught. The 172.16/12 network forms count, in a range, from the commit that brought
them in: the older commits carry the project's own compose bases from before there was a rule for them.

## Not run in 0.4

`pi-real-lectura` and `pi-real`: not run in 0.4. They need installing on the house's Pi, which the owner keeps untouched. The
catalog's `hardware` entries keep the version they were verified on (0.2), and the guides say the SD image's first start on a real
Pi was tried with 0.3, not again for 0.4.
