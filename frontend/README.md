# Tonatiuh frontend

Static SvelteKit + Svelte 5 + strict TypeScript. It is served as plain files: the Pi renders nothing.

```bash
source ../release/env.sh && npm ci
npm run simulate           # simulated API with state and invented data, on :4010 (users admin and lector; any PIN except 9999 and 8888)
npm run dev                # development; API=http://… for another API
npm run build && npm run serve   # the build with the real CSP, on http://localhost:4173
```

| Command | What it does |
|---|---|
| `npm run check` · `npm run lint` | Types and style, no warnings allowed |
| `npm test` | Unit tests and the rules on the CSS |
| `npm run browser` | Playwright with `/usr/bin/chromium-browser` (`CHROMIUM=` for another one; run `npm run build` first) |
| `npm run real` | The UI against the real core, collector and executor with fake devices, in an isolated network (about 10 min; needs Go; `BACKEND=folder` rehearses another backend; `NO_BUILD=1` skips the build) |
| `npm run weigh` | Initial JS in kB gzip; fails above 200 |
| `npm run measure` | fps, idle and memory per device and level (about 8 min) |
| `npm run identical` | Builds twice and compares byte by byte (`TONATIUH_VERSION` sets the version) |
| `LONG=8 npx playwright test v11 -g 24/7` | Long wall run, about 5 min |
| `npm run screenshots` | Redoes `docs/screenshots/` (English) and `docs/es/capturas/` (Spanish) from the simulator |
| `npm run screenshots:tutorials` | Redoes `docs/img/tutorials/en/` and `docs/img/tutorials/es/` |

**Where things are.** `tools/generate.mjs` takes from the contract the types, who may do what, the events and the server texts; it also
draws the glows and splits the logo into layers. `src/lib/api` client and SSE · `src/lib/state` session, live, levels, readings · `src/lib/home` isometric,
3D, floor plans, wall · `src/lib/network` editor and switch · `src/lib/devices` · `src/lib/operations` comparison · `src/lib/cameras` go2rtc.

**Rules the tests enforce.** Only `transform` and `opacity` are animated; nothing infinite; no filters or blurs; no WebGL outside 3D; still or
hidden, zero frames; no `style=""` in templates and no outside addresses (CSP without `unsafe-inline`). A new motion announces itself with
`level.animating(ms)` so it is measured.

**When deploying.** The gateway sends the CSP from `tools/serve.mjs`, serves `.br`/`.gz`, `index.html` for any unknown route, and long caching
only under `/_app/immutable/`.
