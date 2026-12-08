// Guardas de idioma (ADR 0011): nada de texto suelto, catálogos iguales en claves, datos y plurales, y la base basta para lo primero que se ve.
import { existsSync, readdirSync, readFileSync, statSync } from 'node:fs';
import { dirname, join, normalize } from 'node:path';
import { parse } from 'svelte/compiler';
import { describe, expect, it } from 'vitest';
import esBase from '../../src/lib/idioma/es/base';
import esResto from '../../src/lib/idioma/es/resto';
import enBase from '../../src/lib/idioma/en/base';
import enResto from '../../src/lib/idioma/en/resto';

const archivos = (d: string): string[] => readdirSync(d).flatMap((f) => { const r = `${d}/${f}`; return statSync(r).isDirectory() ? (/generado|idioma$/.test(r) ? [] : archivos(r)) : /\.(svelte|ts)$/.test(r) && !r.endsWith('.d.ts') ? [r] : []; });
const fuentes = [...archivos('src'), 'src/lib/idioma/valores.ts'].map((f) => ({ f, t: readFileSync(f, 'utf8') }));
type N = { type?: string; start?: number; end?: number; [k: string]: unknown };
const esN = (x: unknown): x is N => !!x && typeof x === 'object';
const PRE = '<script lang="ts">';
const arbol = (f: string, t: string) => parse(f.endsWith('.svelte') ? t : `${PRE}${t}</script>`, { modern: true }) as unknown as { fragment: N; instance?: { content: N }; module?: { content: N } };

const LETRAS = /[A-Za-zÁÉÍÓÚáéíóúñÑ]{2}/;
/** Siglas, marcas, unidades y ejemplos que se escriben igual en los dos idiomas. */
const IGUAL = /^(?:[\s\d.,:;·×«»()[\]/%°+−–—>→…?¿!¡$#"'-]|Aa|MAC|IP|DHCP|VLAN|SNR|SSH|PIN|PoE|UPS|CPU|RAM|AP|DVR|Wi-Fi|WiFi|TP-Link|Tonatiuh|Syslog|MSE|WebRTC|dBm|Mb\/s|Gb\/s|kb\/s|kWh|Wh|MHz|GHz|GB|MB|kB|fps|min|ms|cm|kW|W|°C|MXN|NFD|Ctrl|ID|x|y|h|d|s|m|A|B|E)+$/;
/** Lo que un literal de código puede ser sin ser texto para personas. */
const humano = (s: string) => {
  if (!LETRAS.test(s) || IGUAL.test(s.trim())) return false;
  if (/^(https?:|[#/.]|M-?[\d.]|data:|@|--|var\(|translate|rotate|scale|rgb|cubic|:root|application\/|image\/|text\/|\$)/.test(s)) return false;
  if (/[áéíóúñÁÉÍÓÚÑ¿¡«»…]/.test(s)) return true;
  if (/(^|\s)[.#][\w-]+|\[[\w-]+(=|\])|=>|;\s*codecs=|^circle\(|px \S*px$|"\]/.test(s)) return false;
  if (/^(min|max|calc)\(|\b\d+(px|fr|vh|vw|rem)\b|^(Escape|Enter|Home|End|Tab|Delete|Backspace|Arrow\w+|Page\w+|Control|Shift)$/.test(s)) return false;
  return /[A-Za-z] [a-z]{2}/.test(s) || /^[A-Z][a-z]{2}/.test(s);
};
const ATR = /^(aria-label|aria-valuetext|aria-description|title|placeholder|alt|titulo|nota|vacio|etiqueta|texto|data-e|ayuda|boton|nada|label|unidad)$/;
const NOARG = new Set(['di', 'GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'querySelector', 'querySelectorAll', 'closest', 'matchMedia', 'getItem', 'setItem', 'removeItem', 'replace', 'test', 'match', 'split', 'join', 'createElementNS', 'createElement', 'getExtension', 'get', 'set', 'has', 'append', 'setAttribute', 'addEventListener', 'removeEventListener', 'warn']);

function sueltos(f: string, t: string): string[] {
  const r: string[] = [], a = arbol(f, t);
  const js = (n: unknown, p?: N): void => {
    if (Array.isArray(n)) { n.forEach((x) => js(x, p)); return; }
    if (!esN(n) || (n.type && /^(TS(Type|Interface|Literal|Union)|Import|ExportAll)/.test(n.type)) || n.type === 'TaggedTemplateExpression') return;
    if (n.type === 'Literal' && typeof n.value === 'string') { if (humano(n.value)) r.push(n.value); return; }
    if (n.type === 'TemplateLiteral') { const s = (n.quasis as N[]).map((q) => (q.value as { cooked: string }).cooked).join('¦'); if (humano(s.replaceAll('¦', '')) || /(^|[\s,(])(de|en|a|con|desde|hace|canal|puerto|y|por|el|las) ¦|¦ (de|en|a|con|y|por) /.test(s)) r.push(s.replaceAll('¦', '{}')); js(n.expressions, n); return; }
    if (n.type === 'BinaryExpression' && /^[!=]==?$/.test(String(n.operator))) { for (const l of [n.left, n.right] as N[]) if (l.type !== 'Literal') js(l, n); return; }
    if (n.type === 'SwitchCase') { js(n.consequent, n); return; }
    if (n.type === 'Property' || n.type === 'PropertyDefinition') { js(n.value, n); return; }
    if (n.type === 'NewExpression' && /^(RegExp|Error)$/.test(String((n.callee as N).name))) return;
    if (n.type === 'CallExpression') { const c = n.callee as N, nom = String(c.type === 'MemberExpression' ? (c.property as N).name : c.name); js(c, n); for (const x of n.arguments as N[]) if (!(NOARG.has(nom) && (x.type === 'Literal' || x.type === 'TemplateLiteral'))) js(x, n); return; }
    for (const k in n) if (!['loc', 'metadata', 'typeAnnotation', 'typeArguments', 'typeParameters', 'returnType'].includes(k)) js(n[k], n);
  };
  /** Lo que una expresión del marcado puede llegar a pintar: ahí ni una palabra suelta en minúsculas. */
  const sale = (n: unknown): void => {
    if (!esN(n)) return;
    if (n.type === 'Literal' && typeof n.value === 'string' && LETRAS.test(n.value) && !IGUAL.test(n.value.trim()) && !humano(n.value)) r.push(n.value);
    else if (n.type === 'ConditionalExpression') { sale(n.consequent); sale(n.alternate); } else if (n.type === 'LogicalExpression') { if (n.operator !== '&&') sale(n.left); sale(n.right); } else if (n.type === 'TemplateLiteral') (n.expressions as N[]).forEach(sale);
  };
  const marca = (n: unknown): void => {
    if (Array.isArray(n)) { n.forEach(marca); return; }
    if (!esN(n) || n.type === 'Comment' || n.type === 'StyleSheet') return;
    if (n.type === 'StyleDirective') { for (const v of [n.value].flat() as N[]) if (esN(v) && v.type === 'ExpressionTag') js(v.expression); return; }
    if (n.type === 'ExpressionTag') { sale(n.expression); js(n.expression); return; }
    if (n.type === 'Text') { if (LETRAS.test(String(n.data)) && !IGUAL.test(String(n.data).trim())) r.push(String(n.data).trim()); return; }
    if (n.type === 'Attribute') {
      if (Array.isArray(n.value)) for (const v of n.value as N[]) { if (v.type === 'Text') { if (ATR.test(String(n.name)) && LETRAS.test(String(v.data)) && !IGUAL.test(String(v.data).trim())) r.push(`${String(n.name)}=${String(v.data)}`); } else js(v.expression); } else if (esN(n.value)) js((n.value as N).expression);
      return;
    }
    for (const k in n) { if (['loc', 'metadata', 'name'].includes(k)) continue; const x = n[k]; if (['expression', 'test', 'key', 'declaration', 'context', 'parameters'].includes(k)) js(x); else if (k === 'value' && n.type === 'AwaitBlock') js(x); else marca(x); }
  };
  if (f.endsWith('.svelte')) marca(a.fragment);
  js(a.instance?.content); js(a.module?.content);
  return r;
}

/** `di` al cargar un módulo quedaría pegado al primer idioma. */
function alCargar(f: string, t: string): string[] {
  const r: string[] = [], a = arbol(f, t);
  const ve = (n: unknown): void => {
    if (Array.isArray(n)) { n.forEach(ve); return; }
    if (!esN(n) || /^(FunctionDeclaration|FunctionExpression|ArrowFunctionExpression|ClassDeclaration|ClassBody)$/.test(n.type ?? '')) return;
    if (n.type === 'CallExpression' && ['di', 'valor', 'sinDato'].includes(String((n.callee as N).name))) r.push(String(((n.arguments as N[])[0] as N | undefined)?.value));
    for (const k in n) if (k !== 'loc') ve(n[k]);
  };
  ve(f.endsWith('.svelte') ? a.module?.content : a.instance?.content);
  return r;
}

type Cat = Record<string, Record<string, string | { one: string; other: string }>>;
const es = { ...esBase, ...esResto } as unknown as Cat, en = { ...enBase, ...enResto } as unknown as Cat;
const huecos = (s: string) => [...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]!).sort();
const plano = (c: Cat) => Object.entries(c).flatMap(([s, d]) => Object.entries(d).map(([k, m]) => [`${s}.${k}`, m] as const));

describe('texto', () => {
  it('ningún texto suelto en componentes ni módulos', () => { expect(fuentes.flatMap(({ f, t }) => sueltos(f, t).map((x) => `${f}: ${x}`))).toEqual([]); });
  it('ningún módulo toma un texto al cargar', () => { expect(fuentes.flatMap(({ f, t }) => alCargar(f, t).map((x) => `${f}: ${x}`))).toEqual([]); });
  it('la guarda sí ve lo suelto', () => {
    expect(sueltos('a.svelte', '<p>Hola a todos</p>')).toEqual(['Hola a todos']);
    expect(sueltos('a.svelte', '<b title="Cerrar" aria-label={x ? "Abrir menú" : y}></b>')).toEqual(['title=Cerrar', 'Abrir menú']);
    expect(sueltos('a.svelte', "<p>{x ? 'abierto' : y ?? 'nada'}</p><p class={x ? 'abierta' : ''}></p>")).toEqual(['abierto', 'nada']);
    expect(sueltos('a.ts', "const a = `de ${b}`; const c = 'Sin dato';")).toEqual(['de {}', 'Sin dato']);
    expect(sueltos('a.svelte', '{#if x}<p class="t-ok">{di("comun.si")} <b>MAC</b> {n} dBm</p>{/if}')).toEqual([]);
    expect(alCargar('a.ts', "export const A = di('comun.si'); export const f = () => di('comun.no'); export const o = { get x() { return di('comun.si'); }, y: di('comun.tipo') };")).toEqual(['comun.si', 'comun.tipo']);
  });
});

describe('catálogos', () => {
  // English is the canonical catalog (0.3): Spanish is its translation, key for key.
  it('mismas secciones y claves', () => { expect(plano(es).map(([k]) => k).sort()).toEqual(plano(en).map(([k]) => k).sort()); });
  it('mismos datos y misma forma', () => {
    const E = new Map(plano(es)), mal: string[] = [];
    for (const [k, m] of plano(en)) {
      const o = E.get(k)!;
      if (typeof m !== typeof o) { mal.push(`${k}: forma`); continue; }
      if (typeof m === 'string') { if (huecos(m).join() !== huecos(o as string).join()) mal.push(`${k}: ${huecos(m).join()} / ${huecos(o as string).join()}`); } else {
        const x = o as typeof m, todos = (y: typeof m) => [...new Set([...huecos(y.one), ...huecos(y.other), 'n'])].sort().join();
        if (todos(m) !== todos(x)) mal.push(`${k}: ${todos(m)} / ${todos(x)}`);
        if (huecos(m.other).includes('n') && !huecos(x.other).includes('n')) mal.push(`${k}: sin {n}`);
      }
    }
    expect(mal).toEqual([]);
  });
  it('nada vacío ni con llaves sueltas', () => { for (const c of [es, en]) for (const [k, m] of plano(c)) for (const s of typeof m === 'string' ? [m] : [m.one, m.other]) { expect(s.trim(), k).not.toBe(''); expect(s.replace(/\{\w+\}/g, ''), k).not.toMatch(/[{}]/); } });
  it('ninguna clave sin usar', () => { const todo = fuentes.map((x) => x.t).join('\n'); expect(plano(en).map(([k]) => k).filter((k) => !todo.includes(`'${k}'`))).toEqual([]); });
});

describe('carga', () => {
  it('lo primero que se ve solo usa la base; el resto llega con su sección', () => {
    const base = new Set(Object.keys(esBase)), vistos = new Set<string>(), mal: string[] = [];
    const ruta = (de: string, a: string) => { const r = a.startsWith('#lib/') ? `src/lib/${a.slice(5)}` : a.startsWith('.') ? normalize(join(dirname(de), a)) : ''; return r && ['', '.ts', '.svelte.ts'].map((x) => r + x).find((x) => existsSync(x) && statSync(x).isFile()); };
    const sigue = (f: string) => { if (vistos.has(f) || f.includes('/idioma/es/') || f.includes('/idioma/en/')) return; vistos.add(f); const t = readFileSync(f, 'utf8').replace(/traer\('resto'\)\.then\(\(\) => import\('[^']+'\)\)/g, ''); for (const m of t.matchAll(/'(\w+)\.\w+'/g)) if (m[1]! in esResto && !base.has(m[1]!)) mal.push(`${f}: ${m[0]}`); for (const m of t.matchAll(/(?:from|import\()\s*'([^']+)'/g)) { const g = ruta(f, m[1]!); if (g) sigue(g); } };
    for (const f of ['src/routes/+layout.svelte', 'src/routes/+page.svelte', 'src/routes/+error.svelte', 'src/routes/pared/+page.svelte']) sigue(f);
    expect(mal).toEqual([]);
  });
});
