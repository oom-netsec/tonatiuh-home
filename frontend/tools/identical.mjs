// Does the same version give the same bytes? Builds twice and compares all of build/ (the .br and .gz too).
import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { readdirSync, readFileSync, statSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

const B = fileURLToPath(new URL('../build', import.meta.url)), env = { ...process.env, TONATIUH_VERSION: process.env.TONATIUH_VERSION ?? 'identical-test' };
const list = (d) => readdirSync(d).sort().flatMap((f) => { const r = `${d}/${f}`; return statSync(r).isDirectory() ? list(r) : [r]; });
const fingerprint = () => { execFileSync('npm', ['run', '-s', 'build'], { env, stdio: ['ignore', 'ignore', 'inherit'] }); return new Map(list(B).map((f) => [f.slice(B.length), createHash('sha256').update(readFileSync(f)).digest('hex')])); };
const a = fingerprint();
await new Promise((ok) => setTimeout(ok, 1100));
const b = fingerprint(), badStreams = [...new Set([...a.keys(), ...b.keys()])].filter((k) => a.get(k) !== b.get(k));
console.log(badStreams.length ? `Different: ${badStreams.join(', ')}` : `Identical: ${a.size} files`);
process.exit(badStreams.length ? 1 : 0);
