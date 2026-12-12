// 0.5: the docs site's theme (tools/docs-theme.mjs), the hook Release's generator calls: the app's own tokens, light and dark,
// phone width, accessible, and nothing from a third party (no scripts, fonts or addresses from outside).
import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { assets, page, TOKENS } from '../../tools/docs-theme.mjs';

type Asset = { path: string; bytes: Uint8Array };
const files: Asset[] = assets();
const text = (p: string) => new TextDecoder().decode(files.find((f) => f.path === p)!.bytes);
const css = text('theme.css');
const html = page({
  lang: 'es', title: 'Guía <de> usuario', body: '<h1 id="guia">Guía</h1><p>Texto</p><pre><code>sh get.sh</code></pre><table><tr><td>a</td></tr></table>', root: '../', version: '0.5.0',
  nav: [{ href: 'index.html', title: 'Inicio', current: false }, { href: 'usuario.html', title: 'Usuario & más', current: true }],
  alternate: { lang: 'en', href: '../user.html' },
});

/** WCAG relative luminance and contrast of two #rrggbb colors. */
const lum = (h: string) => [1, 3, 5].map((i) => parseInt(h.slice(i, i + 2), 16) / 255).map((c) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4)).reduce((s, c, i) => s + c * [0.2126, 0.7152, 0.0722][i]!, 0);
const contrast = (a: string, b: string) => { const [x, y] = [lum(a), lum(b)].sort((m, n) => n - m); return (x! + 0.05) / (y! + 0.05); };

describe('docs site theme', () => {
  it('dark is the app itself: every colour token has the value src/app.css gives it', () => {
    const app = readFileSync('src/app.css', 'utf8').match(/:root \{([^}]*)\}/)![1]!;
    for (const k of ['bg', 'bg-1', 'bg-2', 't1', 't2', 't3', 'metal', 'deep', 'edge', 'edge-strong', 'ok', 'warning', 'down'])
      expect(TOKENS.dark[k], k).toBe(app.match(new RegExp(`--${k}: (#[0-9a-f]{6})`))![1]);
  });
  it('both schemes are in the css: light by default, dark by the system setting', () => {
    expect(css).toMatch(/prefers-color-scheme: dark/);
    expect(css).toContain(`--bg: ${TOKENS.light.bg}`);
    expect(css).toContain(`--bg: ${TOKENS.dark.bg}`);
    expect(css).toMatch(/color-scheme: light dark/);
  });
  it('text and links reach WCAG AA (4.5:1) on every background, in both schemes', () => {
    for (const s of ['light', 'dark'] as const) {
      const t = TOKENS[s];
      for (const bg of [t.bg, t['bg-1'], t['bg-2']]) for (const fg of [t.t1, t.t2, t.t3, t.link]) expect(contrast(fg!, bg!), `${s} ${fg} on ${bg}`).toBeGreaterThanOrEqual(4.5);
    }
  });
  it('the page is accessible and fits a phone', () => {
    expect(html).toMatch(/^<!doctype html>/);
    expect(html).toContain('<html lang="es">');
    expect(html).toContain('<meta name="viewport" content="width=device-width, initial-scale=1">');
    expect(html).toMatch(/<a class="skip" href="#main">/);
    expect(html).toContain('<main id="main">');
    expect(html).toMatch(/<nav aria-label="[^"]+">/);
    expect(html).toContain('<a href="usuario.html" aria-current="page">Usuario &amp; más</a>');
    expect(html).toContain('<title>Guía &lt;de&gt; usuario · Tonatiuh</title>');
    expect(html).toContain('<a href="../user.html" hreflang="en" lang="en">English</a>');
    expect(html).toContain('<link rel="stylesheet" href="../theme.css">');
    expect(html).toContain('0.5.0');
    // No other language: no switch at all, not a dead link.
    const alone = page({ lang: 'en', title: 'T', body: '', root: '', version: '0.5.0', nav: [], alternate: null });
    expect(alone).not.toMatch(/hreflang/);
    expect(html).toContain('<pre tabindex="0"><code>'); // what scrolls sideways can be reached by keyboard (axe scrollable-region-focusable)
    expect(html).toContain('<table tabindex="0">');
    expect(css).toMatch(/overflow-wrap: anywhere/); // long commands and addresses don't push the page sideways
    expect(css).toMatch(/pre \{[^}]*overflow-x: auto/);
    expect(css).toMatch(/:focus-visible/);
    expect(css).toMatch(/prefers-reduced-motion/);
  });
  it('nothing from outside: no scripts, no outside addresses, no imports; fonts and logo are files of the site', () => {
    expect(html).not.toMatch(/<script|<iframe|https?:\/\//i);
    expect(css).not.toMatch(/@import|https?:\/\//);
    for (const f of css.match(/url\('?([^')]+)'?\)/g) ?? []) expect(files.some((a) => f.includes(a.path)), f).toBe(true);
    expect(files.map((f) => f.path)).toEqual(expect.arrayContaining(['theme.css', 'fonts/inter.woff2', 'fonts/oxanium.woff2', 'fonts/jetbrains-mono.woff2', 'brand/logo-dark.svg', 'brand/logo-light.svg']));
  });
});
