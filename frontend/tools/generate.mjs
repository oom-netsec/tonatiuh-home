// Everything computed before building: contract types, the house model, glows, the logo in parts and the editor's CSS.
import { execFileSync } from 'node:child_process';
import { copyFileSync, existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import YAML from 'yaml';
import { spark, grain, halo } from './glow.mjs';

const HERE = fileURLToPath(new URL('..', import.meta.url)), REPO = `${HERE}../`, GEN = `${HERE}src/lib/generated`;
for (const x of [GEN, `${HERE}static/brand`, `${HERE}static/glow`]) mkdirSync(x, { recursive: true });
const writes = (r, t) => writeFileSync(r, t);

execFileSync(process.execPath, [`${HERE}node_modules/openapi-typescript/bin/cli.js`, `${REPO}contract/openapi.yaml`, '-o', `${GEN}/api.d.ts`], { stdio: ['ignore', 'ignore', 'inherit'] });

// Which operations need the admin role and which a PIN: the UI learns it from the contract, not from a separate list.
const api = YAML.parse(readFileSync(`${REPO}contract/openapi.yaml`, 'utf8'));
const ops = {};
for (const [path, ms] of Object.entries(api.paths)) for (const [m, or] of Object.entries(ms)) if (or.operationId) ops[or.operationId] = { m: m.toUpperCase(), path, roles: or['x-roles'], pin: or['x-pin'] };
writes(`${GEN}/operations.ts`, `// Generated from contract/openapi.yaml\nexport const OPERATIONS: Record<string, { m: string; path: string; roles: string[]; pin: boolean }> = ${JSON.stringify(ops)};\n`);
const events = Object.keys(YAML.parse(readFileSync(`${REPO}contract/events.yaml`, 'utf8')).events);
writes(`${GEN}/events.ts`, `// Generated from contract/events.yaml\nexport const EVENTS = ${JSON.stringify(events)} as const;\n`);

// What the server says, in English: the text and the type of its data. The Spanish arrives in every response.
const read = (n) => YAML.parse(readFileSync(`${REPO}contract/texts/${n}.yaml`, 'utf8')), sEs = read('es'), sEn = read('en');
const PAIRS = { pair: 'pair', length: 'length', failure: 'fault at', unknown: 'unknown', ok: 'good', unterminated: 'unterminated', unmeasurable: "can't be measured", open: 'open', shorted: 'shorted', impedance_mismatch: 'impedance mismatch', broken: 'broken', undetermined: 'undetermined' };
const onlyError = (k) => k.startsWith('error.') && !k.startsWith('error.executor.'); // the executor's also go inside a finding or a scheduled change
const inServer = (filter, more, es = false) => `// Generated from contract/texts\nimport type { Server } from '#lib/language/serverTexts';\nexport default ${JSON.stringify({ texts: Object.fromEntries(Object.entries(sEn).filter(([k]) => filter(k)).map(([k, m]) => { const t = es ? sEs[k]?.text ?? m : m; return [k, Object.keys(sEs[k]?.data ?? {}).length ? [t, sEs[k].data] : [t]]; })), ...more })} as Partial<Server>;\n`;
writes(`${GEN}/server-en.ts`, inServer((k) => !onlyError(k), { auditEntry: read('values')['auditEntry.what'], pairs: PAIRS }));
writes(`${GEN}/errors-en.ts`, inServer(onlyError, {}));
writes(`${GEN}/server-es.ts`, inServer((k) => !onlyError(k), {}, true));
writes(`${GEN}/errors-es.ts`, inServer(onlyError, {}, true)); // separate: only downloaded when something fails

const THEMES = { gold: [232, 199, 102], ivory: [244, 239, 228] };
for (const [t, c] of Object.entries(THEMES)) { writes(`${HERE}static/glow/halo-${t}.png`, halo(c)); writes(`${HERE}static/glow/spark-${t}.png`, spark(c)); }
writes(`${HERE}static/glow/grain.png`, grain());

// shortcut: reads marca/ (Spanish file names) until release-0.4 renames it to brand/ (audit 0.4 N18); drop the fallback after that integration.
const BRAND = existsSync(`${REPO}brand`) ? 'brand/' : 'marca/', SRC = (f) => (BRAND === 'brand/' ? f : { 'tonatiuh-horizontal-gold': 'tonatiuh-horizontal-oro', 'tonatiuh-horizontal-ivory': 'tonatiuh-horizontal-marfil', 'tonatiuh-word-gold': 'tonatiuh-palabra-oro', 'tonatiuh-word-ivory': 'tonatiuh-palabra-marfil', 'tonatiuh-icon': 'tonatiuh-icono', 'tonatiuh-small': 'tonatiuh-chico', 'tonatiuh-ivory': 'tonatiuh-marfil' }[f] ?? f);
for (const f of ['tonatiuh-horizontal-gold', 'tonatiuh-horizontal-ivory', 'tonatiuh-word-gold', 'tonatiuh-word-ivory', 'tonatiuh-icon', 'tonatiuh-small']) copyFileSync(`${REPO}${BRAND}${SRC(f)}.svg`, `${HERE}static/brand/${f}.svg`);
// The approved logo, not one stroke changed, split into layers so the entrance can assemble it.
for (const [t, f] of [['gold', 'tonatiuh'], ['ivory', 'tonatiuh-ivory']]) {
  const s = readFileSync(`${REPO}${BRAND}${SRC(f)}.svg`, 'utf8'), defs = s.match(/<defs>[\s\S]*?<\/defs>/)[0];
  copyFileSync(`${REPO}${BRAND}${SRC(f)}.svg`, `${HERE}static/brand/sol-${t}.svg`);
  const shapes = s.replace(defs, '').match(/<(polygon|path|circle)[^>]*\/>/g);
  const pol = shapes.filter((x) => x.startsWith('<polygon')), others = shapes.filter((x) => !x.startsWith('<polygon'));
  const disk = others.filter((x) => /cx="256(\.00)?" cy="256/.test(x)), tNodes = others.slice(others.lastIndexOf(disk.at(-1)) + 1), ring = others.filter((x) => !disk.includes(x) && !tNodes.includes(x));
  const layer = (n, p) => writes(`${HERE}static/brand/${t}-${n}.svg`, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 512 512">${defs}${p.join('')}</svg>`);
  layer('minor', pol.slice(0, 16)); layer('major', pol.slice(16, 32)); layer('ring', ring); layer('disk', disk);
  layer('left-t', [pol[32], pol[34]]); layer('right-t', [pol[33], pol[35], ...tNodes]);
}

// Svelte Flow: its base CSS without the stroke animations (here only transform and opacity are animated).
const flow = readFileSync(`${HERE}node_modules/@xyflow/svelte/dist/base.css`, 'utf8')
  .replace(/@keyframes dashdraw\s*\{[\s\S]*?\n\}/, '').replace(/^\s*animation:.*$/gm, '');
writes(`${GEN}/flow.css`, flow);
