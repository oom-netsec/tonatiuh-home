// The docs site (design 0.5 §3): docs/ and docs/es/ (and the README as each language's index) rendered into v<version>/ and
// v<version>/es/, links following the pages, GitHub's heading ids, nothing from third parties, and a publish that never removes an
// older version. With a small repo built here and with the real docs.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { mkdtempSync, mkdirSync, writeFileSync, readFileSync, existsSync, readdirSync, statSync, symlinkSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, dirname, relative } from 'node:path';
import { fileURLToPath } from 'node:url';
import { build, slugger } from './site.mjs';

const here = dirname(fileURLToPath(import.meta.url));
const root = join(here, '../..');
const repo = 'https://example.com/someone/tonatiuh/';
const fakeList = join(mkdtempSync(join(tmpdir(), 'list-')), 'blocklist'); writeFileSync(fakeList, 'Zorro_Falso\n');   // publish.sh needs one even with a stub guardian

// a theme like Frontend's docs-theme.mjs: page() lays the parts out, assets() gives the stylesheet
const theme = {
  page: ({ lang, title, body, nav, version, alternate, root: r }) =>
    `<!doctype html><html lang="${lang}"><title>${title}</title><link rel="stylesheet" href="${r}theme.css">` +
    `<nav>${nav.map((n) => `<a href="${n.href}"${n.current ? ' aria-current="page"' : ''}>${n.title}</a>`).join('')}</nav>` +
    (alternate ? `<a class="alt" hreflang="${alternate.lang}" href="${alternate.href}">alt</a>` : '') + `<main data-v="${version}">${body}</main></html>`,
  assets: () => [{ path: 'theme.css', bytes: Buffer.from('body{}') }],
};

function files(d, base = d) {
  return readdirSync(d).flatMap((n) => (statSync(join(d, n)).isDirectory() ? files(join(d, n), base) : [relative(base, join(d, n))])).sort();
}
function small() {
  const r = mkdtempSync(join(tmpdir(), 'site-'));
  const w = (p, s) => { mkdirSync(dirname(join(r, p)), { recursive: true }); writeFileSync(join(r, p), s); };
  w('README.md', '# Tonatiuh\n\nSee [install](docs/installation.md#raspberry-pi-writing-the-image), [the licence](LICENSE), ' +
    '[releases](../../releases/latest) and ![shot](docs/screenshots/a.png).\n\n<p align="center"><img src="docs/screenshots/a.png" onerror="alert(1)" alt="a"><img src="brand/logo.svg" alt="logo"></p>\n\n' +
    '<img alt="a>b" src="docs/screenshots/a.png" onerror=alert(3)>\n\n<a href=docs/glossary.md>g</a> <a href=\'docs/glossary.md\'>g</a> [mail](mailto:x@example.com)\n\n' +
    '<p style="background:url(https://other.example/t.gif)">styled</p>\n');
  w('README.es.md', '# Tonatiuh\n\nVe [instalar](docs/es/instalacion.md).\n');
  w('docs/installation.md', '# Installation\n\n## Raspberry Pi: writing the image\n\n## Updating from 0.3\n\n## Updating from 0.3\n\n' +
    '## Ñandú, café & «tildes»\n\nBack to [the start](../README.md) and [devices](devices/README.md#tp-link). Use <device> here; <b>bold</b>.\n' +
    '<script>alert(1)</script>\n');
  w('docs/devices/README.md', '# Devices\n\n## TP-Link\n\n[Cameras](cameras.md), [by hand](cameras.md#by-hand) and [a guide](../../release/signing/tonatiuh-release.pub).\n');
  w('docs/devices/cameras.md', '# Cameras\n\n<a id="by-hand"></a>\n\nText.\n');
  w('docs/glossary.md', '# Glossary\n');
  w('docs/es/instalacion.md', '# Instalación\n\n[Inicio](../../README.es.md)\n');
  w('docs/es/devices/README.md', '# Aparatos\n');
  w('docs/screenshots/a.png', 'png');
  w('brand/logo.svg', '<svg/>'); w('brand/other.svg', '<svg/>');
  // a checkout: the site is built from what git tracks, never from a stray file in the working tree
  const g = (...x) => execFileSync('git', ['-C', r, '-c', 'user.name=x', '-c', 'user.email=x@x.invalid', ...x]);
  g('init', '-q'); g('add', '-A'); g('commit', '-qm', 'x');
  w('docs/untracked.md', '# Not tracked\n'); w('docs/screenshots/untracked.png', 'png');
  return r;
}

test('GitHub slugs: lowercase, punctuation out, spaces to hyphens, repeats numbered', () => {
  const s = slugger();
  assert.equal(s('Raspberry Pi: writing the image'), 'raspberry-pi-writing-the-image');
  assert.equal(s('Updating from 0.3'), 'updating-from-03');
  assert.equal(s('Updating from 0.3'), 'updating-from-03-1');
  assert.equal(s('2. The browser warning and the fingerprint'), '2-the-browser-warning-and-the-fingerprint');
  assert.equal(s('Ñandú, café & «tildes»'), 'ñandú-café--tildes');
});

test('a small repo: pages, links, ids, languages, assets', async () => {
  const src = small(); const out = mkdtempSync(join(tmpdir(), 'out-'));
  await build({ src, out, version: '9.9.9', repo, theme });
  const v = join(out, 'v9.9.9'); const read = (p) => readFileSync(join(v, p), 'utf8');
  assert.deepEqual(files(v), ['devices/cameras.html', 'devices/index.html', 'es/devices/index.html', 'es/index.html', 'es/instalacion.html',
    'glossary.html', 'index.html', 'installation.html', 'repository/brand/logo.svg', 'screenshots/a.png', 'theme.css']);
  const index = read('index.html');
  assert.match(index, /href="installation\.html#raspberry-pi-writing-the-image"/);
  assert.match(index, /href="https:\/\/example\.com\/someone\/tonatiuh\/blob\/v9\.9\.9\/LICENSE"/, 'a file outside docs: the repository at the tag');
  assert.match(index, /href="https:\/\/example\.com\/someone\/tonatiuh\/releases\/latest"/, 'a GitHub page of the repository');
  assert.match(index, /<img src="screenshots\/a\.png" alt="shot"/); assert.match(index, /<img src="screenshots\/a\.png" alt="a">/, 'raw HTML too');
  assert.match(index, /hreflang="es" href="es\/index\.html"/);
  assert.match(index, /<title>Tonatiuh<\/title>/, 'the home page is «Tonatiuh», not «README»');
  assert.match(index, /<nav><a href="index\.html" aria-current="page">Home<\/a><a href="installation\.html">Install<\/a><a href="devices\/index\.html">Devices<\/a><\/nav>/,
    'short nav labels, in a fixed order, without the glossary');
  assert.match(read('es/index.html'), /<nav><a href="index\.html" aria-current="page">Inicio<\/a><a href="instalacion\.html">Instalar<\/a><a href="devices\/index\.html">Aparatos<\/a><\/nav>/);
  assert.match(index, /<img src="repository\/brand\/logo\.svg" alt="logo">/, 'an image from outside docs/: copied, only the ones shown');
  const inst = read('installation.html');
  for (const id of ['raspberry-pi-writing-the-image', 'updating-from-03', 'updating-from-03-1', 'ñandú-café--tildes']) assert.match(inst, new RegExp(`id="${id}"`));
  assert.match(inst, /href="index\.html"/); assert.match(inst, /href="devices\/index\.html#tp-link"/);
  assert.match(inst, /&lt;device&gt;/, 'an unknown tag is shown as text'); assert.match(inst, /<b>bold<\/b>/);
  assert.doesNotMatch(inst, /<script/i, 'no script, ever');
  assert.doesNotMatch(index, /onerror/i, 'no event attributes, also after a quoted «>»');
  assert.equal(index.match(/<a href="glossary\.html">g<\/a>/g)?.length, 2, 'single-quoted and unquoted attributes rewritten like double-quoted ones');
  assert.match(index, /href="mailto:x@example\.com"/); assert.doesNotMatch(index, /style=|other\.example/, 'no style, no URL in it');
  assert.match(inst, /hreflang="es" href="es\/instalacion\.html"/);
  assert.doesNotMatch(read('glossary.html'), /class="alt"/, 'no Spanish page: no language switch');
  const dev = read('devices/index.html');
  assert.match(dev, /href="cameras\.html"/); assert.match(dev, /href="cameras\.html#by-hand"/, 'an anchor set by hand with <a id>'); assert.match(dev, /href="\.\.\/theme\.css"/, 'assets relative to the page');
  assert.match(dev, /href="https:\/\/example\.com\/someone\/tonatiuh\/blob\/v9\.9\.9\/release\/signing\/tonatiuh-release\.pub"/);
  assert.match(read('es/instalacion.html'), /href="index\.html"/); assert.match(read('es/instalacion.html'), /hreflang="en" href="\.\.\/installation\.html"/);
  assert.match(read('es/instalacion.html'), /href="\.\.\/theme\.css"/);
  assert.match(readFileSync(join(out, 'index.html'), 'utf8'), /url=v9\.9\.9\/index\.html/, 'the root index points to this version');
});

test('only what git tracks: an untracked page or image under docs/ is not published', async () => {
  const src = small(); const out = mkdtempSync(join(tmpdir(), 'out-'));
  await build({ src, out, version: '9.9.9', repo, theme });
  assert.ok(!existsSync(join(out, 'v9.9.9/untracked.html')) && !existsSync(join(out, 'v9.9.9/screenshots/untracked.png')), 'an untracked file reached the site');
});

test('raw HTML: attribute values escaped, a stray «<» or «>» escaped, comments dropped', async () => {
  const src = small(); const out = mkdtempSync(join(tmpdir(), 'out-'));
  writeFileSync(join(src, 'docs/glossary.md'), '# Glossary\n\n<p title=\'" onmouseover="alert(5)\'>t</p>\n\n<p>1 < 2 > 0</p>\n\n<!-- a private note -->\n');
  await build({ src, out, version: '9.9.9', repo, theme });
  const g = readFileSync(join(out, 'v9.9.9/glossary.html'), 'utf8');
  assert.match(g, /<p title="&quot; onmouseover=&quot;alert\(5\)">/); assert.doesNotMatch(g, /onmouseover="/);
  assert.match(g, /1 &lt; 2 &gt; 0/); assert.doesNotMatch(g, /private note/);
});

test('an untracked image under brand/ or a tracked symbolic link stops the build', async () => {
  let src = small(); writeFileSync(join(src, 'brand/untracked.svg'), '<svg/>'); writeFileSync(join(src, 'docs/glossary.md'), '# Glossary\n\n![x](../brand/untracked.svg)\n');
  await assert.rejects(build({ src, out: mkdtempSync(join(tmpdir(), 'out-')), version: '9.9.9', repo, theme }), /untracked\.svg: not an image under brand\//);
  for (const name of ['docs/link.png', 'docs/link.md', 'brand/link.svg']) {   // the target is git-ignored: a link would publish it all the same
    src = small(); mkdirSync(join(src, '.secret')); writeFileSync(join(src, '.secret/x.txt'), 'secret'); writeFileSync(join(src, '.gitignore'), '.secret/\n');
    symlinkSync(relative(dirname(join(src, name)), join(src, '.secret/x.txt')), join(src, name));
    if (name.startsWith('brand/')) writeFileSync(join(src, 'docs/glossary.md'), '# Glossary\n\n![x](../brand/link.svg)\n');
    execFileSync('git', ['-C', src, 'add', '-A']);
    await assert.rejects(build({ src, out: mkdtempSync(join(tmpdir(), 'out-')), version: '9.9.9', repo, theme }), new RegExp(`${name.replace('.', '\\.')}: a symbolic link`), name);
  }
});

test('a link to a page or anchor that does not exist stops the build', async () => {
  const src = small(); writeFileSync(join(src, 'docs/glossary.md'), '# Glossary\n\n[x](installation.md#nowhere)\n');
  await assert.rejects(build({ src, out: mkdtempSync(join(tmpdir(), 'out-')), version: '9.9.9', repo, theme }), /installation\.md#nowhere/);
});
test('a link to a page that does not exist stops the build', async () => {
  const src = small(); writeFileSync(join(src, 'docs/glossary.md'), '# Glossary\n\n[x](nowhere.md)\n');
  await assert.rejects(build({ src, out: mkdtempSync(join(tmpdir(), 'out-')), version: '9.9.9', repo, theme }), /nowhere\.md: no such page/);
});

test('only http, https and mailto links; nothing loaded from another site; an image outside docs/ only from brand/', async () => {
  for (const [line, why] of [['[x](javascript:alert(4))', /javascript:alert\(4\): not an http/], ["<a href='javascript:alert(4)'>x</a>", /javascript:alert\(4\): not an http/],
    ['<a href=javascript:alert(4)>x</a>', /javascript:alert\(4\): not an http/], ['[x](//other.example/)', /other\.example\/: not an http/],
    ['[x](https:other.md)', /https:other\.md: not an http/], ['<a href="http:glossary.md">x</a>', /http:glossary\.md: not an http/],
    ['[x](%zz.md)', /docs\/glossary\.md: %zz\.md: a bad % escape/],
    ["<img src='https://other.example/t.gif'>", /t\.gif: an image from another site/], ['![x](https://other.example/t.gif)', /t\.gif: an image from another site/],
    ['<img srcset="screenshots/a.png 1x, https://other.example/t.gif 2x">', /t\.gif: an image from another site/],
    ['![x](../.secret/note.txt)', /note\.txt: not an image under brand\//], ['![x](../brand/notes.txt)', /notes\.txt: not an image under brand\//],
    ['![x](../release/x.png)', /x\.png: not an image under brand\//], ['![x](../../up.png)', /up\.png: not an image under brand\//], ["<img src='../nowhere/none.png'>", /none\.png: not an image under brand\//]]) {
    const src = small(); const w = (p, s) => { mkdirSync(dirname(join(src, p)), { recursive: true }); writeFileSync(join(src, p), s); };
    w('.secret/note.txt', 'secret'); w('brand/notes.txt', 'notes'); w('release/x.png', 'png'); w('docs/glossary.md', `# Glossary\n\n${line}\n`);
    execFileSync('git', ['-C', src, 'add', '-A']);
    await assert.rejects(build({ src, out: mkdtempSync(join(tmpdir(), 'out-')), version: '9.9.9', repo, theme }), why, line);
  }
});

test('a repository URL: https, a host and a path, nothing else', async () => {
  for (const r of ['https://user:token@example.com/someone/tonatiuh/', 'https://example.com/some<one/tonatiuh/', 'https://example.com/', 'https://example.com/someone/', 'http://example.com/someone/tonatiuh/'])
    await assert.rejects(build({ src: small(), out: mkdtempSync(join(tmpdir(), 'out-')), version: '9.9.9', repo: r, theme }), /not a repository URL/, r);
});

test('the real docs: every internal link and anchor resolves, nothing from third parties', async () => {
  const out = mkdtempSync(join(tmpdir(), 'out-'));
  await build({ src: root, out, version: '9.9.9', repo, theme });
  const v = join(out, 'v9.9.9'); const all = files(v).filter((f) => f.endsWith('.html'));
  assert.ok(all.includes('index.html') && all.includes('es/index.html') && all.includes('devices/index.html') && all.includes('es/usuario.html'));
  for (const f of all) {
    const h = readFileSync(join(v, f), 'utf8');
    assert.doesNotMatch(h, /<script|<iframe|<link[^>]+href="https?:/i, `${f}: a script, a frame or an outside stylesheet`);
    assert.doesNotMatch(h, /\ssrc="(https?:)?\/\//i, `${f}: something loaded from another site`);
    for (const [, href, id] of h.matchAll(/href="([^":#]*\.html)?(?:#([^"]*))?"/g)) {
      const target = href ? join(dirname(join(v, f)), href) : join(v, f);
      assert.ok(existsSync(target), `${f}: ${href} does not exist`);
      if (id) assert.match(readFileSync(target, 'utf8'), new RegExp(`id="${id.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}"`), `${f}: #${id} is not in ${href || f}`);
    }
  }
});

test('marked is the site builder\'s only, never the app\'s', () => {
  const lock = JSON.parse(readFileSync(join(root, 'frontend/package-lock.json'), 'utf8'));
  assert.ok(!Object.keys(lock.packages).some((p) => p.endsWith('node_modules/marked')), 'marked is in the frontend lockfile');
  const mine = JSON.parse(readFileSync(join(here, 'package-lock.json'), 'utf8')).packages['node_modules/marked'];
  assert.equal(mine.version, '18.3.0'); assert.ok(mine.dev, 'a devDependency'); assert.match(mine.integrity, /^sha512-/);
  assert.match(readFileSync(join(root, 'THIRD-PARTY-NOTICES.md'), 'utf8'), /marked 18\.3\.0[\s\S]*MIT/, 'its licence in the notices');
  const notices = readFileSync(join(root, 'THIRD-PARTY-NOTICES.md'), 'utf8');
  for (const [f, p] of [['Inter', 'inter'], ['JetBrains Mono', 'jetbrains-mono'], ['Oxanium', 'oxanium']]) {
    const v = lock.packages[`node_modules/@fontsource-variable/${p}`].version;   // the notices say the version the app ships
    assert.ok(notices.includes(`## ${f} (@fontsource-variable/${p} ${v}, OFL-1.1)`), `${f} ${v}'s heading in the notices`);
    assert.match(notices.slice(notices.indexOf(`## ${f} (`)), /^[^\n]*\n[\s\S]*?SIL OPEN FONT LICENSE/, `${f}'s licence in the notices`);
  }
});

test('publish with the real guardian and the blocklist: a term in a page stops it; the exact repository URL does not', () => {
  const t = mkdtempSync(join(tmpdir(), 'pubg-')); const pages = join(t, 'pages'); const built = join(t, 'built');
  const git = (...a) => execFileSync('git', ['-C', pages, '-c', 'user.name=x', '-c', 'user.email=x@x.invalid', ...a], { encoding: 'utf8' });
  mkdirSync(pages); execFileSync('git', ['init', '-q', '-b', 'gh-pages', pages]); writeFileSync(join(pages, 'index.html'), 'root'); git('add', '-A'); git('commit', '-qm', 'old');
  writeFileSync(join(t, 'blocklist'), 'Zorro_Falso\n');
  const url = 'https://example.com/Zorro_Falso/tonatiuh/';
  const env = { ...process.env, TONATIUH_BLOCKLIST: join(t, 'blocklist'), TONATIUH_REPO_URL: url }; delete env.TONATIUH_TEST; delete env.TONATIUH_GUARDIAN;
  const publish = (page) => { rmSync(built, { recursive: true, force: true }); mkdirSync(join(built, 'v9.9.9'), { recursive: true });
    writeFileSync(join(built, 'v9.9.9/index.html'), page); writeFileSync(join(built, 'index.html'), '<a href="v9.9.9/index.html">x</a>');
    try { execFileSync(join(here, 'publish.sh'), [built, pages, '9.9.9'], { env, stdio: 'pipe' }); return true; } catch { return false; } };
  const head = () => git('rev-parse', 'HEAD');
  let h = head();
  assert.equal(publish('<p>wifi Zorro_Falso</p>'), false, 'a blocklist term in a page was published'); assert.equal(head(), h, 'a commit was made');
  assert.equal(publish(`<p>by <a href="${url}">the repository</a> Zorro_Falso</p>`), false, 'the handle outside the URL was published'); assert.equal(head(), h);
  assert.equal(publish(`<p><a href="${url}blob/v9.9.9/LICENSE">licence</a></p>`), true, 'the exact repository URL was refused'); assert.notEqual(head(), h);
});

test('publish: a new version is added next to the older ones, which stay as they were', () => {
  const t = mkdtempSync(join(tmpdir(), 'pub-')); const pages = join(t, 'pages'); const built = join(t, 'built');
  const git = (...a) => execFileSync('git', ['-C', pages, '-c', 'user.name=x', '-c', 'user.email=x@x.invalid', ...a], { encoding: 'utf8' });
  mkdirSync(join(pages, 'v0.4.9'), { recursive: true }); execFileSync('git', ['init', '-q', '-b', 'gh-pages', pages]);
  writeFileSync(join(pages, 'v0.4.9/index.html'), 'old'); writeFileSync(join(pages, 'index.html'), 'root'); git('add', '-A'); git('commit', '-qm', 'old');
  mkdirSync(join(built, 'v9.9.9'), { recursive: true }); writeFileSync(join(built, 'v9.9.9/index.html'), 'new'); writeFileSync(join(built, 'index.html'), 'newroot');
  // the guardian reads the site staged as docs-site/ (its allowlist names docs-site/<version>/…, the v<version> folder, for the site's images and fonts)
  const g = join(t, 'guardian'); writeFileSync(g, `#!/bin/sh\n[ -f "$1/docs-site/v9.9.9/index.html" ] && [ -f "$1/docs-site/index.html" ] && echo "$1" >${join(t, 'seen')}\n`, { mode: 0o755 });
  execFileSync(join(here, 'publish.sh'), [built, pages, '9.9.9'], { env: { ...process.env, TONATIUH_TEST: '1', TONATIUH_BLOCKLIST: fakeList, TONATIUH_REPO_URL: repo, TONATIUH_GUARDIAN: g } });
  assert.ok(existsSync(join(t, 'seen')), 'the guardian got the site staged under docs-site/');
  assert.equal(readFileSync(join(pages, 'v0.4.9/index.html'), 'utf8'), 'old', 'the older version is kept');
  assert.equal(readFileSync(join(pages, 'v9.9.9/index.html'), 'utf8'), 'new'); assert.equal(readFileSync(join(pages, 'index.html'), 'utf8'), 'newroot');
  assert.match(git('log', '--format=%s', '-1'), /9\.9\.9/); assert.equal(git('status', '--porcelain'), '');
  assert.throws(() => execFileSync(join(here, 'publish.sh'), [built, pages, '0.4.9'], { env: { ...process.env, TONATIUH_TEST: '1', TONATIUH_BLOCKLIST: fakeList, TONATIUH_REPO_URL: repo, TONATIUH_GUARDIAN: '/bin/true' }, stdio: 'pipe' }),
    'a built folder that is not the version asked for');
  writeFileSync(join(built, 'v9.9.9/index.html'), 'leak');
  mkdirSync(join(built, 'v0.4.9')); writeFileSync(join(built, 'v0.4.9/index.html'), 'other');
  assert.throws(() => execFileSync(join(here, 'publish.sh'), [built, pages, '9.9.9'], { env: { ...process.env, TONATIUH_TEST: '1', TONATIUH_BLOCKLIST: fakeList, TONATIUH_REPO_URL: repo, TONATIUH_GUARDIAN: '/bin/true' }, stdio: 'pipe' }),
    'a built folder with another version in it');
  assert.equal(readFileSync(join(pages, 'v0.4.9/index.html'), 'utf8'), 'old'); assert.equal(readFileSync(join(pages, 'v9.9.9/index.html'), 'utf8'), 'new');
  execFileSync('rm', ['-r', join(built, 'v0.4.9')]);
  writeFileSync(join(built, 'v9.9.9/index.html'), 'leak');
  assert.throws(() => execFileSync(join(here, 'publish.sh'), [built, pages, '9.9.9'], { env: { ...process.env, TONATIUH_TEST: '1', TONATIUH_BLOCKLIST: fakeList, TONATIUH_REPO_URL: repo, TONATIUH_GUARDIAN: '/bin/false' }, stdio: 'pipe' }),
    'the guardian says no: nothing is published');
  assert.equal(readFileSync(join(pages, 'v9.9.9/index.html'), 'utf8'), 'new');
});

test('publish: the root index points to the newest stable version, never to an rc or an older one published later', () => {
  const t = mkdtempSync(join(tmpdir(), 'pubr-')); const pages = join(t, 'pages'); const built = join(t, 'built');
  const git = (...a) => execFileSync('git', ['-C', pages, '-c', 'user.name=x', '-c', 'user.email=x@x.invalid', ...a], { encoding: 'utf8' });
  mkdirSync(pages); execFileSync('git', ['init', '-q', '-b', 'gh-pages', pages]); writeFileSync(join(pages, 'index.html'), 'root'); git('add', '-A'); git('commit', '-qm', 'old');
  const publish = (v) => { rmSync(built, { recursive: true, force: true }); mkdirSync(join(built, `v${v}`), { recursive: true });
    writeFileSync(join(built, `v${v}/index.html`), v); writeFileSync(join(built, 'index.html'), `url=v${v}/index.html`);
    execFileSync(join(here, 'publish.sh'), [built, pages, v], { env: { ...process.env, TONATIUH_TEST: '1', TONATIUH_BLOCKLIST: fakeList, TONATIUH_REPO_URL: repo, TONATIUH_GUARDIAN: '/bin/true' }, stdio: 'pipe' }); };
  publish('9.9.9'); assert.equal(readFileSync(join(pages, 'index.html'), 'utf8'), 'url=v9.9.9/index.html');
  for (const v of ['9.9.8', '9.9.10-rc.1']) {
    publish(v); assert.equal(readFileSync(join(pages, `v${v}/index.html`), 'utf8'), v, `v${v} is published`);
    assert.equal(readFileSync(join(pages, 'index.html'), 'utf8'), 'url=v9.9.9/index.html', `${v} took the root`); assert.equal(git('status', '--porcelain'), '');
  }
  publish('9.9.10'); assert.equal(readFileSync(join(pages, 'index.html'), 'utf8'), 'url=v9.9.10/index.html', 'a newer stable takes it');
});

// a gh-pages checkout with one commit, a fake one-term blocklist, and publish.sh run on a built site holding <page>
function ghPages(name) {
  const t = mkdtempSync(join(tmpdir(), name)); const pages = join(t, 'pages'); const built = join(t, 'built');
  const git = (...a) => execFileSync('git', ['-C', pages, '-c', 'user.name=x', '-c', 'user.email=x@x.invalid', ...a], { encoding: 'utf8' });
  mkdirSync(pages); execFileSync('git', ['init', '-q', '-b', 'gh-pages', pages]); writeFileSync(join(pages, 'index.html'), 'root'); git('add', '-A'); git('commit', '-qm', 'old');
  const list = join(t, 'blocklist'); writeFileSync(list, 'Zorro_Falso\n');
  const clean = { ...process.env, TONATIUH_REPO_URL: repo };
  for (const k of ['TONATIUH_TEST', 'TONATIUH_GUARDIAN', 'TONATIUH_BLOCKLIST', 'TONATIUH_LISTA_NEGRA']) delete clean[k];
  const publish = (page, env, to = pages) => { rmSync(built, { recursive: true, force: true }); mkdirSync(join(built, 'v9.9.9'), { recursive: true });
    writeFileSync(join(built, 'v9.9.9/index.html'), page); writeFileSync(join(built, 'index.html'), '<a href="v9.9.9/index.html">x</a>');
    try { return { status: 0, out: execFileSync(join(here, 'publish.sh'), [built, to, '9.9.9'], { env: { ...clean, ...env }, stdio: 'pipe', encoding: 'utf8' }) }; }
    catch (e) { return { status: e.status, out: e.stdout + e.stderr }; } };
  return { t, pages, list, git, publish, head: () => git('rev-parse', 'HEAD') };
}

test('publish: a missing, unreadable, empty or comments-only blocklist is refused in every mode, TONATIUH_TEST included', () => {
  const { t, list, publish, head } = ghPages('publ-'); const h = head();
  const empty = join(t, 'empty'); writeFileSync(empty, '');
  const comments = join(t, 'comments'); writeFileSync(comments, '# a comment\n\n   \n');
  const locked = join(t, 'locked'); writeFileSync(locked, 'Zorro_Falso\n', { mode: 0 });
  for (const [why, env] of [['no list', {}], ['TONATIUH_TEST alone', { TONATIUH_TEST: '1' }], ['TONATIUH_TEST and a stub', { TONATIUH_TEST: '1', TONATIUH_GUARDIAN: '/bin/true' }],
    ['a missing file', { TONATIUH_BLOCKLIST: join(t, 'none') }], ['an unreadable file', { TONATIUH_BLOCKLIST: locked }], ['a folder', { TONATIUH_BLOCKLIST: t }],
    ['an empty file', { TONATIUH_BLOCKLIST: empty }], ['an empty file in a test', { TONATIUH_TEST: '1', TONATIUH_GUARDIAN: '/bin/true', TONATIUH_BLOCKLIST: empty }],
    ['only comments', { TONATIUH_BLOCKLIST: comments }], ['only comments in a test', { TONATIUH_TEST: '1', TONATIUH_BLOCKLIST: comments }]]) {
    assert.equal(publish('<p>wifi Zorro_Falso</p>', env).status, 2, why); assert.equal(head(), h, `${why}: a commit was made`);
  }
  // with a list, the real guardian runs unless both TONATIUH_TEST and TONATIUH_GUARDIAN are set
  for (const [why, env] of [['TONATIUH_GUARDIAN without TONATIUH_TEST', { TONATIUH_GUARDIAN: '/bin/true' }], ['TONATIUH_TEST without a stub', { TONATIUH_TEST: '1' }],
    ['the Spanish alias', { TONATIUH_LISTA_NEGRA: list }]]) {
    assert.equal(publish('<p>wifi Zorro_Falso</p>', { TONATIUH_BLOCKLIST: list, ...env }).status, 1, why); assert.equal(head(), h, `${why}: a commit was made`);
  }
  assert.equal(publish('<p>clean</p>', { TONATIUH_LISTA_NEGRA: list }).status, 0, 'the alias TONATIUH_LISTA_NEGRA works'); assert.notEqual(head(), h);
});

test('publish: the commit is the maintainer\'s at +0000 whatever GIT_AUTHOR_*/GIT_COMMITTER_* say', () => {
  const { list, git, publish } = ghPages('pubi-');
  const env = { TONATIUH_TEST: '1', TONATIUH_GUARDIAN: '/bin/true', TONATIUH_BLOCKLIST: list, GIT_AUTHOR_NAME: 'Other', GIT_AUTHOR_EMAIL: 'other@example.com',
    GIT_AUTHOR_DATE: '2026-01-02T03:04:05+0530', GIT_COMMITTER_NAME: 'Other', GIT_COMMITTER_EMAIL: 'other@example.com', GIT_COMMITTER_DATE: '2026-01-02T03:04:05+0530' };
  assert.equal(publish('<p>x</p>', env).status, 0);
  assert.equal(git('log', '-1', '--format=%an %ae %cn %ce'), 'zylant zylant@casa-panel.local zylant zylant@casa-panel.local\n');
  assert.match(git('log', '-1', '--format=%ai|%ci'), /^[^|]+ \+0000\|[^|]+ \+0000\n$/);
});

test('publish: the printed push command quotes the checkout\'s path', () => {
  const { t, list, publish } = ghPages('pubq-'); const odd = join(t, 'pa ges $(echo x);');
  execFileSync('git', ['clone', '-q', join(t, 'pages'), odd]);
  const r = publish('<p>x</p>', { TONATIUH_TEST: '1', TONATIUH_GUARDIAN: '/bin/true', TONATIUH_BLOCKLIST: list }, odd);
  assert.equal(r.status, 0, r.out);
  const arg = /push it with: git -C (.*) push <repository> gh-pages/.exec(r.out)?.[1]; assert.ok(arg, r.out);
  assert.equal(execFileSync('bash', ['-c', `printf %s ${arg}`], { encoding: 'utf8' }), odd, 'the path as printed is not the path when pasted into a shell');
});

test('publish: the same content twice is not an error; a failed copy puts the checkout back', () => {
  const { t, list, git, publish, head } = ghPages('pubt-'); const env = { TONATIUH_TEST: '1', TONATIUH_GUARDIAN: '/bin/true', TONATIUH_BLOCKLIST: list };
  assert.equal(publish('<p>x</p>', env).status, 0); const h = head();
  const again = publish('<p>x</p>', env); assert.equal(again.status, 0, again.out); assert.equal(head(), h); assert.match(again.out, /nothing new/);
  // a cp that fails halfway when it copies into the checkout: a new file is already there (untracked: only git clean takes it away)
  const bin = join(t, 'bin'); mkdirSync(bin); const dest = join(t, 'pages/v9.9.9');
  writeFileSync(join(bin, 'cp'), `#!/bin/sh\ncase "$*" in *"${dest}") mkdir -p "${dest}"; echo half > "${dest}/new.html"; exit 1;; esac\nexec /usr/bin/cp "$@"\n`, { mode: 0o755 });
  assert.notEqual(publish('<p>y</p>', { ...env, PATH: `${bin}:${process.env.PATH}` }).status, 0, 'a failed copy went green');
  assert.equal(head(), h); assert.equal(git('status', '--porcelain'), '', 'the checkout was left dirty');
  assert.equal(readFileSync(join(t, 'pages/v9.9.9/index.html'), 'utf8'), '<p>x</p>', 'the published version was lost');
  assert.equal(publish('<p>y</p>', env).status, 0, 'the next run is refused'); assert.notEqual(head(), h);
});
