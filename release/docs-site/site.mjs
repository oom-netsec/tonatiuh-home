// The docs site (design 0.5 §3): the same pages as the repository, not a second source. README.md and docs/ become v<version>/,
// README.es.md and docs/es/ become v<version>/es/; x.md → x.html, README.md → index.html; docs/'s images are copied. Links follow the
// pages (a link to anything outside them goes to the repository at the version's tag), headings get GitHub's ids, and a link to a page
// or anchor that does not exist stops the build. Raw HTML keeps only a few harmless tags; anything else is shown as text. The look
// comes from Frontend's theme (frontend/tools/docs-theme.mjs: page() and assets()); nothing is loaded from anywhere else.
// Usage: node site.mjs <out> <version> <repository URL, ending in /> [theme module]
import { Marked } from 'marked';
import { readFileSync, writeFileSync, mkdirSync, copyFileSync } from 'node:fs';
import { execFileSync } from 'node:child_process';
import { join, dirname, posix, resolve } from 'node:path';
import { fileURLToPath, pathToFileURL } from 'node:url';

// the pages in both languages that are each other's translation; docs/<x> and docs/es/<x> with the same name are too
const PAIRS = [['README.md', 'README.es.md'], ['docs/installation.md', 'docs/es/instalacion.md'], ['docs/user.md', 'docs/es/usuario.md'],
  ['docs/connectors.md', 'docs/es/conectores.md'], ['docs/agents.md', 'docs/es/agentes.md']];
const NAV = { // the site's menu: short labels, in this order (a page that is not there is left out)
  en: [['README.md', 'Home'], ['docs/installation.md', 'Install'], ['docs/user.md', 'User guide'], ['docs/tutorials/README.md', 'Tutorials'],
    ['docs/devices/README.md', 'Devices'], ['docs/connectors.md', 'Connectors'], ['docs/agents.md', 'Agents']],
  es: [['README.es.md', 'Inicio'], ['docs/es/instalacion.md', 'Instalar'], ['docs/es/usuario.md', 'Guía'], ['docs/es/tutorials/README.md', 'Tutoriales'],
    ['docs/es/devices/README.md', 'Aparatos'], ['docs/es/conectores.md', 'Conectores'], ['docs/es/agentes.md', 'Agentes']],
};
// raw HTML in the pages: these tags stay (without event attributes), any other is escaped
const TAGS = new Set(['a', 'img', 'br', 'p', 'b', 'i', 'em', 'strong', 'code', 'kbd', 'sub', 'sup', 'details', 'summary', 'picture', 'source']);

export function slugger() { // GitHub's heading ids (github-slugger): repeats get -1, -2…
  const seen = new Map();
  return (text) => {
    const base = text.toLowerCase().replace(/[^\p{L}\p{M}\p{N}\p{Pc} -]/gu, '').replace(/ /g, '-');
    let s = base; const n = seen.get(base) ?? 0;
    if (n) s = `${base}-${n}`;
    seen.set(base, n + 1);
    return s;
  };
}

const esc = (s) => s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;');
const unesc = (s) => s.replace(/&lt;/g, '<').replace(/&gt;/g, '>').replace(/&quot;/g, '"').replace(/&#39;/g, "'").replace(/&amp;/g, '&');
const lang = (p) => (p === 'README.es.md' || p.startsWith('docs/es/') ? 'es' : 'en');
function sitePath(p) { // a repository path → its path in the version's folder, or null if it is not part of the site
  if (p === 'README.md') return 'index.html';
  if (p === 'README.es.md') return 'es/index.html';
  if (!p.startsWith('docs/')) return null;
  const d = p.slice(5);
  return d.endsWith('.md') ? d.replace(/(^|\/)README\.md$/, '$1index.md').replace(/\.md$/, '.html') : d;
}
function tracked(src) { // what git tracks in the checkout: the site never takes a stray file from the working tree
  try {
    return new Set(execFileSync('git', ['-C', src, 'ls-files', '-z'], { encoding: 'utf8', maxBuffer: 1 << 28 }).split('\0').filter(Boolean));
  } catch { throw new Error(`${src} is not a git checkout: the site is built from what git tracks`); }
}

export async function build({ src, out, version, repo, theme }) {
  if (!/^\d+\.\d+\.\d+(-rc\.\d+)?$/.test(version)) throw new Error(`not a version: ${version}`);
  if (!/^https:\/\/[^\s"']+\/$/.test(repo)) throw new Error(`not a repository URL ending in /: ${repo}`);
  const git = tracked(src);
  const all = [...git].filter((f) => f.startsWith('docs/')).sort();
  const pages = ['README.md', 'README.es.md', ...all.filter((f) => f.endsWith('.md'))].filter((p) => git.has(p));
  const assets = all.filter((f) => !f.endsWith('.md'));
  const known = new Set([...pages, ...assets]);
  const alt = new Map();
  for (const [a, b] of PAIRS) if (known.has(a) && known.has(b)) { alt.set(a, b); alt.set(b, a); }
  for (const p of pages) if (p.startsWith('docs/es/') && known.has(`docs/${p.slice(8)}`)) { alt.set(p, `docs/${p.slice(8)}`); alt.set(`docs/${p.slice(8)}`, p); }
  const rel = (from, to) => posix.relative(posix.dirname(from), to) || posix.basename(to);
  const ids = new Map(); const checks = []; const errors = [];

  const shown = new Set();   // images from outside docs/ (the README's logo): copied under repository/<path>
  function link(url, page, image = false) { // a link or image source in <page>, as it goes in the site
    if (/^[a-z][a-z0-9+.-]*:/i.test(url) || url.startsWith('//')) return url;
    const [path, anchor] = url.split('#', 2); const hash = anchor === undefined ? '' : `#${anchor}`;
    if (!path) { if (anchor) checks.push({ page, target: page, anchor, url }); return url; }
    let p = posix.normalize(posix.join(posix.dirname(page), decodeURI(path)));
    if (p.startsWith('../')) return repo + p.replace(/^(\.\.\/)+/, '') + hash;   // a GitHub page of the repository (releases…)
    if (!known.has(p) && known.has(posix.join(p, 'README.md'))) p = posix.join(p, 'README.md');
    const s = sitePath(p);
    if (!s && image && git.has(p)) { shown.add(p); return rel(sitePath(page), `repository/${p}`); }
    if (!s) return `${repo}blob/v${version}/${p}${hash}`;
    if (!known.has(p)) { errors.push(`${page}: ${url}: no such page or file`); return url; }
    if (anchor && p.endsWith('.md')) checks.push({ page, target: p, anchor, url });
    return rel(sitePath(page), s) + hash;
  }
  const raw = (html, page, pageIds) => html.replace(/<(\/?)([a-zA-Z][\w-]*)([^>]*)>/g, (all, close, tag, attrs) => {
    if (!TAGS.has(tag.toLowerCase())) return esc(all);
    for (const [, , id] of attrs.matchAll(/\s(id|name)\s*=\s*"([^"]*)"/gi)) pageIds.add(id);   // an anchor set by hand
    attrs = attrs.replace(/\s+on\w+\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)/gi, '')
      .replace(/(\s(?:href|src|srcset)\s*=\s*)"([^"]*)"/gi, (m, a, u) => `${a}"${esc(link(unesc(u), page, !/href/i.test(a)))}"`);
    return `<${close}${tag}${attrs}>`;
  });

  const rendered = new Map();
  for (const page of pages) {
    const slug = slugger(); const pageIds = new Set(); let title = null;
    const md = new Marked({
      gfm: true,
      renderer: {
        heading({ tokens, depth }) {
          const inner = this.parser.parseInline(tokens);
          const text = unesc(inner.replace(/<[^>]*>/g, ''));
          const id = slug(text); pageIds.add(id); title ??= depth === 1 ? text : null;
          return `<h${depth} id="${esc(id)}">${inner}</h${depth}>\n`;
        },
        link({ href, title: t, tokens }) {
          return `<a href="${esc(link(href, page))}"${t ? ` title="${esc(t)}"` : ''}>${this.parser.parseInline(tokens)}</a>`;
        },
        image({ href, title: t, text }) {
          return `<img src="${esc(link(href, page, true))}" alt="${esc(text)}"${t ? ` title="${esc(t)}"` : ''}>`;
        },
        html({ text }) { return raw(text, page, pageIds); },
      },
    });
    const body = md.parse(readFileSync(join(src, page), 'utf8'));
    ids.set(page, pageIds); rendered.set(page, { body, title: page.startsWith('README') ? 'Tonatiuh' : (title ?? posix.basename(page, '.md')) });
  }
  for (const c of checks) if (!ids.get(c.target)?.has(c.anchor)) errors.push(`${c.page}: ${c.url}: no such anchor`);
  if (errors.length) throw new Error(`the site has broken links:\n${errors.join('\n')}`);

  const v = join(out, `v${version}`);
  const write = (p, data) => { mkdirSync(dirname(join(v, p)), { recursive: true }); writeFileSync(join(v, p), data); };
  for (const page of pages) {
    const s = sitePath(page); const l = lang(page); const { body, title } = rendered.get(page);
    const nav = NAV[l].filter(([p]) => rendered.has(p)).map(([p, label]) => ({ title: label, href: rel(s, sitePath(p)), current: p === page }));
    const a = alt.get(page);
    const root = posix.relative(posix.dirname(s), '.') ;
    write(s, theme.page({ lang: l, title, body, nav, version, alternate: a ? { lang: lang(a), href: rel(s, sitePath(a)) } : null, root: root ? `${root}/` : '' }));
  }
  for (const f of assets) { mkdirSync(dirname(join(v, sitePath(f))), { recursive: true }); copyFileSync(join(src, f), join(v, sitePath(f))); }
  for (const f of shown) { mkdirSync(dirname(join(v, 'repository', f)), { recursive: true }); copyFileSync(join(src, f), join(v, 'repository', f)); }
  for (const { path, bytes } of theme.assets()) write(path, bytes);
  writeFileSync(join(out, 'index.html'), `<!doctype html><html lang="en"><meta charset="utf-8"><title>Tonatiuh</title>` +
    `<meta http-equiv="refresh" content="0; url=v${version}/index.html"><a href="v${version}/index.html">Tonatiuh ${version}</a></html>\n`);
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const [out, version, repo, themePath] = process.argv.slice(2);
  if (!out || !version || !repo) { console.error('usage: node site.mjs <out> <version> <repository URL, ending in /> [theme module]'); process.exit(2); }
  const here = dirname(fileURLToPath(import.meta.url));
  const theme = await import(pathToFileURL(resolve(themePath ?? join(here, '../../frontend/tools/docs-theme.mjs'))).href);
  await build({ src: join(here, '../..'), out, version, repo, theme });
  console.log(`${out}/v${version}/ and ${out}/index.html`);
}
