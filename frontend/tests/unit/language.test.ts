// Guardas de idioma (ADR 0011): nada de texto suelto, catálogos iguales en claves, datos y plurales, y la base basta para lo primero que se ve.
import { existsSync, readdirSync, readFileSync, statSync } from 'node:fs';
import { dirname, join, normalize } from 'node:path';
import { parse } from 'svelte/compiler';
import { describe, expect, it } from 'vitest';
import isBase from '../../src/lib/language/es/base';
import isRest from '../../src/lib/language/es/rest';
import inBase from '../../src/lib/language/en/base';
import inRest from '../../src/lib/language/en/rest';

const archivos = (d: string): string[] => readdirSync(d).flatMap((f) => { const r = `${d}/${f}`; return statSync(r).isDirectory() ? (/generated|language$/.test(r) ? [] : archivos(r)) : /\.(svelte|ts)$/.test(r) && !r.endsWith('.d.ts') ? [r] : []; });
const sources = [...archivos('src'), 'src/lib/language/values.ts'].map((f) => ({ f, t: readFileSync(f, 'utf8') }));
type N = { type?: string; start?: number; end?: number; [k: string]: unknown };
const isN = (x: unknown): x is N => !!x && typeof x === 'object';
const PRE = '<script lang="ts">';
const tree = (f: string, t: string) => parse(f.endsWith('.svelte') ? t : `${PRE}${t}</script>`, { modern: true }) as unknown as { fragment: N; instance?: { content: N }; module?: { content: N } };

const LETTERS = /[A-Za-zÁÉÍÓÚáéíóúñÑ]{2}/;
/** Siglas, marcas, unidades y ejemplos que se escriben igual en los dos idiomas. */
const SAME = /^(?:[\s\d.,:;·×«»()[\]/%°+−–—>→…?¿!¡$#"'-]|Aa|MAC|IP|DHCP|VLAN|SNR|SSH|PIN|PoE|UPS|CPU|RAM|AP|DVR|Wi-Fi|WiFi|TP-Link|OpenWrt|MikroTik|RouterOS|UniFi|Omada|OPNsense|FRITZ|Box|TR-064|Netgear|Tonatiuh|Syslog|MSE|WebRTC|dBm|Mb\/s|Gb\/s|kb\/s|kWh|Wh|MHz|GHz|GB|MB|kB|fps|min|ms|cm|kW|W|°C|MXN|NFD|Ctrl|ID|x|y|h|d|s|m|A|B|E)+$/;
/** Lo que un literal de código puede ser sin ser texto para personas. */
const human = (s: string) => {
  if (!LETTERS.test(s) || SAME.test(s.trim())) return false;
  if (/^(https?:|[#/.]|M-?[\d.]|data:|@|--|var\(|translate|rotate|scale|rgb|cubic|:root|application\/|image\/|text\/|\$)/.test(s)) return false;
  if (/[áéíóúñÁÉÍÓÚÑ¿¡«»…]/.test(s)) return true;
  if (/(^|\s)[.#][\w-]+|\[[\w-]+(=|\])|=>|;\s*codecs=|^circle\(|px \S*px$|"\]/.test(s)) return false;
  if (/^(min|max|calc)\(|\b\d+(px|fr|vh|vw|rem)\b|^(Escape|Enter|Home|End|Tab|Delete|Backspace|Arrow\w+|Page\w+|Control|Shift)$/.test(s)) return false;
  return /[A-Za-z] [a-z]{2}/.test(s) || /^[A-Z][a-z]{2}/.test(s);
};
const ATR = /^(aria-label|aria-valuetext|aria-description|title|placeholder|alt|titulo|nota|vacio|etiqueta|texto|data-e|ayuda|boton|nada|label|unidad)$/;
const NOARG = new Set(['tr', 'GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'querySelector', 'querySelectorAll', 'closest', 'matchMedia', 'getItem', 'setItem', 'removeItem', 'replace', 'test', 'match', 'split', 'join', 'createElementNS', 'createElement', 'getExtension', 'get', 'set', 'has', 'append', 'setAttribute', 'addEventListener', 'removeEventListener', 'warn']);

function loose(f: string, t: string): string[] {
  const r: string[] = [], a = tree(f, t);
  const js = (n: unknown, p?: N): void => {
    if (Array.isArray(n)) { n.forEach((x) => js(x, p)); return; }
    if (!isN(n) || (n.type && /^(TS(Type|Interface|Literal|Union)|Import|ExportAll)/.test(n.type)) || n.type === 'TaggedTemplateExpression') return;
    if (n.type === 'Literal' && typeof n.value === 'string') { if (human(n.value)) r.push(n.value); return; }
    if (n.type === 'TemplateLiteral') { const s = (n.quasis as N[]).map((q) => (q.value as { cooked: string }).cooked).join('¦'); if (human(s.replaceAll('¦', '')) || /(^|[\s,(])(de|en|a|con|desde|hace|canal|puerto|y|por|el|las) ¦|¦ (de|en|a|con|y|por) /.test(s)) r.push(s.replaceAll('¦', '{}')); js(n.expressions, n); return; }
    if (n.type === 'BinaryExpression' && /^[!=]==?$/.test(String(n.operator))) { for (const l of [n.left, n.right] as N[]) if (l.type !== 'Literal') js(l, n); return; }
    if (n.type === 'SwitchCase') { js(n.consequent, n); return; }
    if (n.type === 'Property' || n.type === 'PropertyDefinition') { js(n.value, n); return; }
    if (n.type === 'NewExpression' && /^(RegExp|Error)$/.test(String((n.callee as N).name))) return;
    if (n.type === 'CallExpression') { const c = n.callee as N, name = String(c.type === 'MemberExpression' ? (c.property as N).name : c.name); js(c, n); for (const x of n.arguments as N[]) if (!(NOARG.has(name) && (x.type === 'Literal' || x.type === 'TemplateLiteral'))) js(x, n); return; }
    for (const k in n) if (!['loc', 'metadata', 'typeAnnotation', 'typeArguments', 'typeParameters', 'returnType'].includes(k)) js(n[k], n);
  };
  /** Lo que una expresión del marcado puede llegar a pintar: ahí ni una palabra suelta en minúsculas. */
  const exits = (n: unknown): void => {
    if (!isN(n)) return;
    if (n.type === 'Literal' && typeof n.value === 'string' && LETTERS.test(n.value) && !SAME.test(n.value.trim()) && !human(n.value)) r.push(n.value);
    else if (n.type === 'ConditionalExpression') { exits(n.consequent); exits(n.alternate); } else if (n.type === 'LogicalExpression') { if (n.operator !== '&&') exits(n.left); exits(n.right); } else if (n.type === 'TemplateLiteral') (n.expressions as N[]).forEach(exits);
  };
  const brand = (n: unknown): void => {
    if (Array.isArray(n)) { n.forEach(brand); return; }
    if (!isN(n) || n.type === 'Comment' || n.type === 'StyleSheet') return;
    if (n.type === 'StyleDirective') { for (const v of [n.value].flat() as N[]) if (isN(v) && v.type === 'ExpressionTag') js(v.expression); return; }
    if (n.type === 'ExpressionTag') { exits(n.expression); js(n.expression); return; }
    if (n.type === 'Text') { if (LETTERS.test(String(n.data)) && !SAME.test(String(n.data).trim())) r.push(String(n.data).trim()); return; }
    if (n.type === 'Attribute') {
      if (Array.isArray(n.value)) for (const v of n.value as N[]) { if (v.type === 'Text') { if (ATR.test(String(n.name)) && LETTERS.test(String(v.data)) && !SAME.test(String(v.data).trim())) r.push(`${String(n.name)}=${String(v.data)}`); } else js(v.expression); } else if (isN(n.value)) js((n.value as N).expression);
      return;
    }
    for (const k in n) { if (['loc', 'metadata', 'name'].includes(k)) continue; const x = n[k]; if (['expression', 'test', 'key', 'declaration', 'context', 'parameters'].includes(k)) js(x); else if (k === 'value' && n.type === 'AwaitBlock') js(x); else brand(x); }
  };
  if (f.endsWith('.svelte')) brand(a.fragment);
  js(a.instance?.content); js(a.module?.content);
  return r;
}

/** `di` al cargar un módulo quedaría pegado al primer idioma. */
function onLoad(f: string, t: string): string[] {
  const r: string[] = [], a = tree(f, t);
  const sees = (n: unknown): void => {
    if (Array.isArray(n)) { n.forEach(sees); return; }
    if (!isN(n) || /^(FunctionDeclaration|FunctionExpression|ArrowFunctionExpression|ClassDeclaration|ClassBody)$/.test(n.type ?? '')) return;
    if (n.type === 'CallExpression' && ['tr', 'value', 'noValue'].includes(String((n.callee as N).name))) r.push(String(((n.arguments as N[])[0] as N | undefined)?.value));
    for (const k in n) if (k !== 'loc') sees(n[k]);
  };
  sees(f.endsWith('.svelte') ? a.module?.content : a.instance?.content);
  return r;
}

type Cat = Record<string, Record<string, string | { one: string; other: string }>>;
const es = { ...isBase, ...isRest } as unknown as Cat, en = { ...inBase, ...inRest } as unknown as Cat;
const gaps = (s: string) => [...s.matchAll(/\{(\w+)\}/g)].map((m) => m[1]!).sort();
const floorPlan = (c: Cat) => Object.entries(c).flatMap(([s, d]) => Object.entries(d).map(([k, m]) => [`${s}.${k}`, m] as const));

describe('text', () => {
  it('ningún texto suelto en componentes ni módulos', () => { expect(sources.flatMap(({ f, t }) => loose(f, t).map((x) => `${f}: ${x}`))).toEqual([]); });
  it('ningún módulo toma un texto al cargar', () => { expect(sources.flatMap(({ f, t }) => onLoad(f, t).map((x) => `${f}: ${x}`))).toEqual([]); });
  it('la guarda sí ve lo suelto', () => {
    expect(loose('a.svelte', '<p>Hola a todos</p>')).toEqual(['Hola a todos']);
    expect(loose('a.svelte', '<b title="Cerrar" aria-label={x ? "Abrir menú" : y}></b>')).toEqual(['title=Cerrar', 'Abrir menú']);
    expect(loose('a.svelte', "<p>{x ? 'abierto' : y ?? 'nada'}</p><p class={x ? 'abierta' : ''}></p>")).toEqual(['abierto', 'nada']);
    expect(loose('a.ts', "const a = `de ${b}`; const c = 'Sin dato';")).toEqual(['de {}', 'Sin dato']);
    expect(loose('a.svelte', '{#if x}<p class="t-ok">{tr("common.yes")} <b>MAC</b> {n} dBm</p>{/if}')).toEqual([]);
    expect(onLoad('a.ts', "export const A = tr('common.yes'); export const f = () => tr('common.no'); export const o = { get x() { return tr('common.yes'); }, y: tr('common.type') };")).toEqual(['common.yes', 'common.type']);
  });
});

describe('catálogos', () => {
  // English is the canonical catalog (0.3): Spanish is its translation, key for key.
  it('mismas secciones y claves', () => { expect(floorPlan(es).map(([k]) => k).sort()).toEqual(floorPlan(en).map(([k]) => k).sort()); });
  it('mismos datos y misma forma', () => {
    const E = new Map(floorPlan(es)), badStreams: string[] = [];
    for (const [k, m] of floorPlan(en)) {
      const or = E.get(k)!;
      if (typeof m !== typeof or) { badStreams.push(`${k}: forma`); continue; }
      if (typeof m === 'string') { if (gaps(m).join() !== gaps(or as string).join()) badStreams.push(`${k}: ${gaps(m).join()} / ${gaps(or as string).join()}`); } else {
        const x = or as typeof m, all = (y: typeof m) => [...new Set([...gaps(y.one), ...gaps(y.other), 'n'])].sort().join();
        if (all(m) !== all(x)) badStreams.push(`${k}: ${all(m)} / ${all(x)}`);
        if (gaps(m.other).includes('n') && !gaps(x.other).includes('n')) badStreams.push(`${k}: sin {n}`);
      }
    }
    expect(badStreams).toEqual([]);
  });
  it('nada vacío ni con llaves sueltas', () => { for (const c of [es, en]) for (const [k, m] of floorPlan(c)) for (const s of typeof m === 'string' ? [m] : [m.one, m.other]) { expect(s.trim(), k).not.toBe(''); expect(s.replace(/\{\w+\}/g, ''), k).not.toMatch(/[{}]/); } });
  it('ninguna clave sin usar', () => { const all = sources.map((x) => x.t).join('\n'); expect(floorPlan(en).map(([k]) => k).filter((k) => !all.includes(`'${k}'`))).toEqual([]); });
});

describe('load', () => {
  it('lo primero que se ve solo usa la base; el resto llega con su sección', () => {
    const base = new Set(Object.keys(isBase)), seen = new Set<string>(), badStreams: string[] = [];
    const path = (de: string, a: string) => { const r = a.startsWith('#lib/') ? `src/lib/${a.slice(5)}` : a.startsWith('.') ? normalize(join(dirname(de), a)) : ''; return r && ['', '.ts', '.svelte.ts'].map((x) => r + x).find((x) => existsSync(x) && statSync(x).isFile()); };
    const still_there = (f: string) => { if (seen.has(f) || f.includes('/language/es/') || f.includes('/language/en/')) return; seen.add(f); const t = readFileSync(f, 'utf8').replace(/fetch\('rest'\)\.then\(\(\) => import\('[^']+'\)\)/g, ''); for (const m of t.matchAll(/'(\w+)\.\w+'/g)) if (m[1]! in isRest && !base.has(m[1]!)) badStreams.push(`${f}: ${m[0]}`); for (const m of t.matchAll(/(?:from|import\()\s*'([^']+)'/g)) { const g = path(f, m[1]!); if (g) still_there(g); } };
    for (const f of ['src/routes/+layout.svelte', 'src/routes/+page.svelte', 'src/routes/+error.svelte', 'src/routes/wall/+page.svelte']) still_there(f);
    expect(badStreams).toEqual([]);
  });
});
