// Todo lo que se calcula antes de compilar: tipos del contrato, maqueta de la casa, brillos, logo por partes y CSS del editor.
import { execFileSync } from 'node:child_process';
import { copyFileSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import YAML from 'yaml';
import { chispa, grano, halo } from './brillo.mjs';

const AQUI = fileURLToPath(new URL('..', import.meta.url)), REPO = `${AQUI}../`, GEN = `${AQUI}src/lib/generado`;
for (const x of [GEN, `${AQUI}static/marca`, `${AQUI}static/brillo`]) mkdirSync(x, { recursive: true });
const escribe = (r, t) => writeFileSync(r, t);

execFileSync(process.execPath, [`${AQUI}node_modules/openapi-typescript/bin/cli.js`, `${REPO}contrato/openapi.yaml`, '-o', `${GEN}/api.d.ts`], { stdio: ['ignore', 'ignore', 'inherit'] });

// Qué operación pide rol admin y cuáles PIN: la interfaz lo sabe por el contrato, no por una lista aparte.
const api = YAML.parse(readFileSync(`${REPO}contrato/openapi.yaml`, 'utf8'));
const ops = {};
for (const [ruta, ms] of Object.entries(api.paths)) for (const [m, o] of Object.entries(ms)) if (o.operationId) ops[o.operationId] = { m: m.toUpperCase(), ruta, roles: o['x-roles'], pin: o['x-pin'] };
escribe(`${GEN}/operaciones.ts`, `// Generado de contrato/openapi.yaml\nexport const OPERACIONES: Record<string, { m: string; ruta: string; roles: string[]; pin: boolean }> = ${JSON.stringify(ops)};\n`);
const eventos = Object.keys(YAML.parse(readFileSync(`${REPO}contrato/eventos.yaml`, 'utf8')).eventos);
escribe(`${GEN}/eventos.ts`, `// Generado de contrato/eventos.yaml\nexport const EVENTOS = ${JSON.stringify(eventos)} as const;\n`);

// Lo que dice el servidor, en inglés (contrato 1.5): texto y tipo de sus datos. El español llega en cada respuesta.
const leer = (n) => YAML.parse(readFileSync(`${REPO}contrato/textos/${n}.yaml`, 'utf8')), sEs = leer('es'), sEn = leer('en');
const PARES = { par: 'pair', largo: 'length', falla: 'fault at', desconocido: 'unknown', bien: 'good', 'sin terminar': 'unterminated', 'no se puede medir': "can't be measured", abierto: 'open', 'en corto': 'shorted', 'impedancia mala': 'impedance mismatch', roto: 'broken', indeterminado: 'undetermined' };
const soloError = (k) => k.startsWith('error.') && !k.startsWith('error.ejecutor.'); // los del ejecutor también van dentro de un hallazgo
const servidorEn = (filtro, mas) => `// Generado de contrato/textos\nimport type { Servidor } from '#lib/idioma/servidor';\nexport default ${JSON.stringify({ textos: Object.fromEntries(Object.entries(sEn).filter(([k]) => filtro(k)).map(([k, m]) => [k, Object.keys(sEs[k]?.datos ?? {}).length ? [m, sEs[k].datos] : [m]])), ...mas })} as Partial<Servidor>;\n`;
escribe(`${GEN}/servidor-en.ts`, servidorEn((k) => !soloError(k), { asiento: leer('valores')['asiento.que'], pares: PARES }));
escribe(`${GEN}/errores-en.ts`, servidorEn(soloError, {})); // aparte: solo se bajan si algo falla

const TEMAS = { oro: [232, 199, 102], marfil: [244, 239, 228] };
for (const [t, c] of Object.entries(TEMAS)) { escribe(`${AQUI}static/brillo/halo-${t}.png`, halo(c)); escribe(`${AQUI}static/brillo/chispa-${t}.png`, chispa(c)); }
escribe(`${AQUI}static/brillo/grano.png`, grano());

for (const f of ['tonatiuh-horizontal-oro', 'tonatiuh-horizontal-marfil', 'tonatiuh-palabra-oro', 'tonatiuh-palabra-marfil', 'tonatiuh-icono', 'tonatiuh-chico']) copyFileSync(`${REPO}marca/${f}.svg`, `${AQUI}static/marca/${f}.svg`);
// El logo aprobado, sin cambiar un trazo, separado en capas para que la entrada lo arme.
for (const [t, f] of [['oro', 'tonatiuh'], ['marfil', 'tonatiuh-marfil']]) {
  const s = readFileSync(`${REPO}marca/${f}.svg`, 'utf8'), defs = s.match(/<defs>[\s\S]*?<\/defs>/)[0];
  copyFileSync(`${REPO}marca/${f}.svg`, `${AQUI}static/marca/sol-${t}.svg`);
  const figuras = s.replace(defs, '').match(/<(polygon|path|circle)[^>]*\/>/g);
  const pol = figuras.filter((x) => x.startsWith('<polygon')), otros = figuras.filter((x) => !x.startsWith('<polygon'));
  const disco = otros.filter((x) => /cx="256(\.00)?" cy="256/.test(x)), nodosT = otros.slice(otros.lastIndexOf(disco.at(-1)) + 1), anillo = otros.filter((x) => !disco.includes(x) && !nodosT.includes(x));
  const capa = (n, p) => escribe(`${AQUI}static/marca/${t}-${n}.svg`, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 512 512">${defs}${p.join('')}</svg>`);
  capa('menores', pol.slice(0, 16)); capa('mayores', pol.slice(16, 32)); capa('anillo', anillo); capa('disco', disco);
  capa('t-izq', [pol[32], pol[34]]); capa('t-der', [pol[33], pol[35], ...nodosT]);
}

// Svelte Flow: su CSS base sin las animaciones de trazo (aquí solo se anima transform y opacity).
const flow = readFileSync(`${AQUI}node_modules/@xyflow/svelte/dist/base.css`, 'utf8')
  .replace(/@keyframes dashdraw\s*\{[\s\S]*?\n\}/, '').replace(/^\s*animation:.*$/gm, '');
escribe(`${GEN}/flow.css`, flow);
