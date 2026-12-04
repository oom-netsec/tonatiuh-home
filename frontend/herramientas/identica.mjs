// ¿La misma versión da los mismos bytes? Compila dos veces y compara todo build/ (también los .br y .gz).
import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { readdirSync, readFileSync, statSync } from 'node:fs';
import { fileURLToPath } from 'node:url';

const B = fileURLToPath(new URL('../build', import.meta.url)), env = { ...process.env, TONATIUH_VERSION: process.env.TONATIUH_VERSION ?? 'prueba-identica' };
const lista = (d) => readdirSync(d).sort().flatMap((f) => { const r = `${d}/${f}`; return statSync(r).isDirectory() ? lista(r) : [r]; });
const huella = () => { execFileSync('npm', ['run', '-s', 'build'], { env, stdio: ['ignore', 'ignore', 'inherit'] }); return new Map(lista(B).map((f) => [f.slice(B.length), createHash('sha256').update(readFileSync(f)).digest('hex')])); };
const a = huella();
await new Promise((ok) => setTimeout(ok, 1100));
const b = huella(), mal = [...new Set([...a.keys(), ...b.keys()])].filter((k) => a.get(k) !== b.get(k));
console.log(mal.length ? `Distintos: ${mal.join(', ')}` : `Idénticas: ${a.size} archivos`);
process.exit(mal.length ? 1 : 0);
