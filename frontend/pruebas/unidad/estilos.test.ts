// Reglas de movimiento sobre el CSS fuente: solo transform y opacity se animan; nada de desenfoques; nada en línea ni de fuera.
import { readdirSync, readFileSync, statSync } from 'node:fs';
import { describe, expect, it } from 'vitest';

const archivos = (d: string): string[] => readdirSync(d).flatMap((f) => { const r = `${d}/${f}`; return statSync(r).isDirectory() ? (f === 'generado' ? [] : archivos(r)) : [r]; });
const fuentes = archivos('src').filter((f) => /\.(svelte|css|ts)$/.test(f)).map((f) => ({ f, t: readFileSync(f, 'utf8') }));
const css = [...fuentes.filter((x) => /\.(svelte|css)$/.test(x.f)), { f: 'flow.css', t: readFileSync('src/lib/generado/flow.css', 'utf8') }].map(({ f, t }) => ({ f, t: f.endsWith('.svelte') ? (/<style>([\s\S]*)<\/style>/.exec(t)?.[1] ?? '') : t }));

describe('lujo sin gastar gráfica', () => {
  it('las transiciones solo tocan transform y opacity', () => {
    for (const { f, t } of css) for (const [, v] of t.matchAll(/transition:\s*([^;}]+)/g)) {
      if (/^none/.test(v!.trim())) continue;
      for (const parte of v!.split(/,(?![^(]*\))/)) expect(['transform', 'opacity'], `${f}: ${v}`).toContain(parte.trim().split(/\s+/)[0]);
    }
  });
  it('los keyframes solo tocan transform y opacity', () => {
    for (const { f, t } of css) for (const m of t.matchAll(/@keyframes\s+([\w-]+)\s*\{((?:[^{}]*\{[^{}]*\})*)\s*\}/g)) for (const [, prop] of m[2]!.matchAll(/([\w-]+)\s*:/g)) expect(m[1]!.endsWith('-plus') ? ['transform', 'opacity', 'filter'] : ['transform', 'opacity'], `${f} @${m[1]}: ${prop}`).toContain(prop);
  });
  it('ninguna animación es infinita', () => { for (const { f, t } of css) expect(t, f).not.toMatch(/\binfinite\b/); });
  it('sin desenfoques, filtros ni backdrop-filter, salvo los declarados de Plus y 3D', () => { for (const { f, t: todo } of css) { const t = todo.replace(/@keyframes [\w-]+-plus \{(?:[^{}]*\{[^{}]*\})*\s*\}/g, '').replace(/:root:is\(\[data-nivel='plus'\], \[data-nivel='tresd'\]\)[^{]*\{[^}]*\}/g, ''); expect(t, f).not.toMatch(/backdrop-filter/); expect(t, f).not.toMatch(/(?<![\w-])filter:/); expect(t, f).not.toMatch(/mix-blend-mode:(?!\s*normal)/); } });
  it('sin style="" fijo en las plantillas (la CSP lo rechaza)', () => { for (const { f, t } of fuentes) if (f.endsWith('.svelte')) expect(t.replace(/<style>[\s\S]*<\/style>/, ''), f).not.toMatch(/\sstyle="/); });
  it('sin direcciones de fuera', () => { for (const { f, t } of fuentes) expect((t.match(/https?:\/\/[^\s'"`)]+/g) ?? []).filter((u) => !u.startsWith('http://www.w3.org')), f).toEqual([]); });
  it('WebGL solo en el nivel 3D', () => { for (const { f, t } of fuentes) if (!/escena\.ts$/.test(f)) expect(t, f).not.toMatch(/getContext\(\s*['"]webgl|from 'three/); });
  it('un solo módulo anima: fuera de movimiento/ y de las partículas y el vuelo no hay .animate(', () => { for (const { f, t } of fuentes) if (!/src\/lib\/(movimiento\/|casa\/Particulas|vuelo\.ts)/.test(f)) expect(t, f).not.toMatch(/\.animate\(/); });
});
