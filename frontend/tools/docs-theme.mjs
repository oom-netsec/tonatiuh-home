// The docs site's theme (0.5), the hook Release's generator calls: `page()` wraps a page's HTML body, `assets()` gives the files
// every page needs (theme.css, the app's own fonts and logo). Dark is the app's palette read from src/app.css; light is its
// paper version. No scripts, no cookies, nothing from outside.
import { readFileSync } from 'node:fs';

const at = (p) => new URL(p, import.meta.url);
const app = readFileSync(at('../src/app.css'), 'utf8').match(/:root \{([^}]*)\}/)[1];
const token = (k) => app.match(new RegExp(`--${k}: (#[0-9a-f]{6})`))[1];
const NAMES = ['bg', 'bg-1', 'bg-2', 't1', 't2', 't3', 'metal', 'deep', 'edge', 'edge-strong', 'ok', 'warning', 'down'];
const dark = Object.fromEntries(NAMES.map((k) => [k, token(k)]));
dark.link = dark.metal;
export const TOKENS = {
  dark,
  light: { bg: '#fbf8f1', 'bg-1': '#f4efe4', 'bg-2': '#ece5d6', t1: '#14120e', t2: '#46423a', t3: '#5b554a', metal: '#8a6a1c', deep: '#6b5210',
    edge: '#ddd4c1', 'edge-strong': '#a8997a', ok: '#3f6b3d', warning: '#94501a', down: '#a8382a', link: '#6b5210' },
};
const vars = (t) => Object.entries(t).map(([k, v]) => `--${k}: ${v};`).join(' ');

const FONTS = [['Inter', 'inter', '100 900'], ['Oxanium', 'oxanium', '200 800'], ['JetBrains Mono', 'jetbrains-mono', '100 800']];
const CSS = `${FONTS.map(([f, file, w]) => `@font-face { font-family: '${f}'; src: url('fonts/${file}.woff2') format('woff2'); font-weight: ${w}; font-display: swap; }`).join('\n')}
:root { color-scheme: light dark; ${vars(TOKENS.light)} --headings: Oxanium, 'Segoe UI', sans-serif; --text-font: Inter, system-ui, sans-serif; --mono: 'JetBrains Mono', ui-monospace, monospace; }
@media (prefers-color-scheme: dark) { :root { ${vars(TOKENS.dark)} } }
*, *::before, *::after { box-sizing: border-box; }
html { -webkit-text-size-adjust: 100%; background: var(--bg); }
body { margin: 0; font: 400 1rem/1.6 var(--text-font); color: var(--t1); background: var(--bg); overflow-wrap: anywhere; }
.skip { position: absolute; left: 1rem; top: -4rem; padding: 0.5rem 1rem; background: var(--bg-2); color: var(--t1); z-index: 1; }
.skip:focus { top: 1rem; }
:focus-visible { outline: 2px solid var(--link); outline-offset: 3px; }
header, main, footer { max-width: 48rem; margin: 0 auto; padding: 0 1rem; }
header { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 0.75rem 1.5rem; padding-block: 1.25rem; border-bottom: 1px solid var(--edge); }
header img { display: block; height: 2rem; width: auto; }
.logo-dark { display: none; } @media (prefers-color-scheme: dark) { .logo-dark { display: block; } .logo-light { display: none; } }
nav ul { display: flex; flex-wrap: wrap; gap: 0.25rem 1rem; margin: 0; padding: 0; list-style: none; }
nav a { color: var(--t2); text-decoration: none; padding-block: 0.6rem; display: inline-block; } nav a:hover, nav a[aria-current] { color: var(--t1); }
nav a[aria-current] { border-bottom: 2px solid var(--metal); }
main { padding-block: 2rem 3rem; }
h1, h2, h3, h4 { font-family: var(--headings); font-weight: 400; line-height: 1.15; text-wrap: balance; margin: 2rem 0 0.75rem; scroll-margin-top: 1rem; }
h1 { font-size: clamp(1.8rem, 1.3rem + 2vw, 2.6rem); font-weight: 300; margin-top: 0; } h2 { font-size: 1.4rem; border-bottom: 1px solid var(--edge); padding-bottom: 0.3rem; } h3 { font-size: 1.1rem; font-weight: 500; }
p, ul, ol, dl, table, pre, blockquote { margin: 0 0 1rem; } li { margin-bottom: 0.3rem; }
a { color: var(--link); text-underline-offset: 0.2em; }
code, pre, kbd { font-family: var(--mono); font-size: 0.88em; }
code { background: var(--bg-1); padding: 0.1em 0.3em; border-radius: 3px; }
pre { background: var(--bg-1); border: 1px solid var(--edge); padding: 0.9rem 1rem; overflow-x: auto; overflow-wrap: normal; border-radius: 3px; } pre code { background: none; padding: 0; }
table { display: block; overflow-x: auto; border-collapse: collapse; max-width: 100%; overflow-wrap: normal; }
th, td { text-align: left; padding: 0.45rem 0.9rem 0.45rem 0; border-bottom: 1px solid var(--edge); vertical-align: top; } th { color: var(--t2); font-weight: 500; }
blockquote { border-left: 3px solid var(--metal); padding: 0.2rem 0 0.2rem 1rem; color: var(--t2); }
img { max-width: 100%; height: auto; } hr { border: 0; border-top: 1px solid var(--edge); margin: 2rem 0; }
footer { padding-block: 1.5rem 2.5rem; border-top: 1px solid var(--edge); color: var(--t2); font-size: 0.9rem; display: flex; flex-wrap: wrap; justify-content: space-between; gap: 0.5rem 1.5rem; }
@media (prefers-reduced-motion: reduce) { *, *::before, *::after { animation: none !important; transition: none !important; scroll-behavior: auto !important; } }
@media print { header nav, .skip, footer a { display: none; } body { background: #fff; color: #000; } }
`;

/** The files every page needs, at the site root: [{ path, bytes }]. */
export function assets() {
  const file = (p) => new Uint8Array(readFileSync(at(p)));
  return [
    { path: 'theme.css', bytes: new TextEncoder().encode(CSS) },
    ...FONTS.map(([, f]) => ({ path: `fonts/${f}.woff2`, bytes: file(`../node_modules/@fontsource-variable/${f}/files/${f}-latin-wght-normal.woff2`) })),
    { path: 'brand/logo-dark.svg', bytes: file('../../brand/tonatiuh-horizontal-gold.svg') },
    { path: 'brand/logo-light.svg', bytes: file('../../brand/tonatiuh-horizontal-light.svg') },
  ];
}

const esc = (s) => String(s).replace(/[&<>"]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[c]);
const LANGUAGE_NAME = { en: 'English', es: 'Español' };
const WORDS = { en: { skip: 'Skip to content', nav: 'Documentation', version: 'Version' }, es: { skip: 'Saltar al contenido', nav: 'Documentación', version: 'Versión' } };

/** One page. `body` is the page's HTML (trusted: the generator's own Markdown output); `root` is the relative path to the site
 * root ('' or '../'…); `nav` [{ title, href, current }] (hrefs relative to the page); `alternate` the same page in the other language { lang, href } or null. */
export function page({ lang, title, body, root, version, nav, alternate }) {
  const w = WORDS[lang] ?? WORDS.en;
  const items = nav.map((n) => `<li><a href="${esc(n.href)}"${n.current ? ' aria-current="page"' : ''}>${esc(n.title)}</a></li>`).join('');
  const other = alternate ? `<a href="${esc(alternate.href)}" hreflang="${esc(alternate.lang)}" lang="${esc(alternate.lang)}">${LANGUAGE_NAME[alternate.lang] ?? esc(alternate.lang)}</a>` : '';
  return `<!doctype html>
<html lang="${esc(lang)}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light dark">
<meta name="referrer" content="no-referrer">
<title>${esc(title)} · Tonatiuh</title>
<link rel="stylesheet" href="${esc(root)}theme.css">
<link rel="icon" href="${esc(root)}brand/logo-light.svg" type="image/svg+xml">
</head>
<body>
<a class="skip" href="#main">${w.skip}</a>
<header>
<a href="${esc(root)}${lang === 'es' ? 'es/' : ''}index.html"><img class="logo-light" src="${esc(root)}brand/logo-light.svg" alt="Tonatiuh" width="125" height="30"><img class="logo-dark" src="${esc(root)}brand/logo-dark.svg" alt="Tonatiuh" width="125" height="30"></a>
<nav aria-label="${w.nav}"><ul>${items}</ul></nav>
</header>
<main id="main">
${body.replace(/<(pre|table)(?=[\s>])/g, '<$1 tabindex="0"')}
</main>
<footer><span>${w.version} ${esc(version)}</span>${other}</footer>
</body>
</html>
`;
}
