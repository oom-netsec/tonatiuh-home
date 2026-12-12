// 0.5: «Help» opens the docs site's page for the screen, pinned to the running version, in the UI's language.
import { describe, expect, it } from 'vitest';
import { existsSync, readFileSync } from 'node:fs';
import { HELP, helpDoc, helpUrl, sitePage } from '../../src/lib/help';

/** GitHub's heading ids (the site generator keeps them, so the catalog's anchors still work). */
const slug = (h: string) => h.trim().toLowerCase().replace(/[^\p{L}\p{N}\s_-]/gu, '').replace(/\s/g, '-');
const anchorsOf = (doc: string) => (readFileSync(`../${doc}`, 'utf8').match(/^#{1,6} .+$/gm) ?? []).map((h) => slug(h.replace(/^#+ /, '')));

describe('help', () => {
  it('every target is a doc that exists, with its anchor, in both languages', () => {
    for (const [, en, es] of HELP)
      for (const [t, dir] of [[en, 'docs/'], [es, 'docs/es/']] as const) {
        const [doc, anchor] = t.split('#');
        expect(existsSync(`../${dir}${doc}`), dir + t).toBe(true);
        if (anchor) expect(anchorsOf(dir + doc!), dir + t).toContain(anchor);
      }
  });
  it('the screen picks its page: the longest matching prefix, home only for itself, the user guide otherwise', () => {
    expect(helpDoc('/cameras/x', 'en')).toBe('user.md#5-cameras');
    expect(helpDoc('/cameras', 'es')).toBe('usuario.md#5-las-cámaras');
    expect(helpDoc('/devices/connectors/add', 'en')).toBe('devices/README.md');
    expect(helpDoc('/', 'en')).toBe('user.md#3-home-and-on-your-network');
    expect(helpDoc('/operations/incidents', 'en')).toBe('user.md');
    expect(helpDoc('/operations/incidents', 'es')).toBe('usuario.md');
  });
  it('a doc becomes its site page: .md to .html, README to index, Spanish under es/', () => {
    expect(sitePage('devices/README.md', 'en')).toBe('devices/index.html');
    expect(sitePage('usuario.md#5-las-cámaras', 'es')).toBe('es/usuario.html#5-las-cámaras');
    expect(sitePage('user.md', 'en')).toBe('user.html');
  });
  it('the address is the base the core gives plus the page; no base or a bad one, no link', () => {
    expect(helpUrl('https://example.invalid/tonatiuh/v0.5.0/', '/cameras', 'es')).toBe('https://example.invalid/tonatiuh/v0.5.0/es/usuario.html#5-las-c%C3%A1maras');
    expect(helpUrl('https://example.invalid/tonatiuh/v0.5.0/', '/settings/users', 'en')).toBe('https://example.invalid/tonatiuh/v0.5.0/user.html#7-accounts-and-roles');
    expect(helpUrl(undefined, '/', 'en')).toBeNull();
    expect(helpUrl('not a url', '/', 'en')).toBeNull();
    expect(helpUrl('javascript:alert(1)//', '/', 'en')).toBeNull();
  });
});
