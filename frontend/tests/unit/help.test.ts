// 0.5: «Help» opens the docs site's page for the screen, pinned to the running version, in the UI's language.
import { describe, expect, it } from 'vitest';
import { existsSync, readFileSync } from 'node:fs';
import YAML from 'yaml';
import { GENERIC_GUIDE } from '../../src/lib/devices/catalog';
import enCommon from '../../src/lib/language/en/common';
import esCommon from '../../src/lib/language/es/common';
import enDevices from '../../src/lib/language/en/devices';
import esDevices from '../../src/lib/language/es/devices';
import { HELP, guideLink, helpDoc, helpUrl, repoGuideLink, repoHelpUrl, sitePage } from '../../src/lib/help';

/** GitHub's heading ids (the site generator keeps them, so the catalog's anchors still work). */
const slug = (h: string) => h.trim().toLowerCase().replace(/[^\p{L}\p{N}\s_-]/gu, '').replace(/\s/g, '-');
const anchorsOf = (doc: string) => (readFileSync(`../${doc}`, 'utf8').match(/^#{1,6} .+$/gm) ?? []).map((h) => slug(h.replace(/^#+ /, '')));

describe('help', () => {
  it('every target is a doc that exists, with its anchor, in both languages', () => {
    for (const [, en, es] of HELP)
      for (const [t, dir] of [[en, 'docs/'], [es, 'docs/es/']] as const) {
        const [doc, anchor] = t.split('#');
        expect(existsSync(`../${dir}${doc}`), dir + t).toBe(true);
        if (anchor) expect(anchorsOf(dir + doc!), dir + t).toContain(decodeURIComponent(anchor));
      }
  });
  it('the screen picks its page: the longest matching prefix, home only for itself, the user guide otherwise', () => {
    expect(helpDoc('/cameras/x', 'en')).toBe('user.md#5-cameras');
    expect(helpDoc('/cameras', 'es')).toBe('usuario.md#5-las-c%C3%A1maras');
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
  const site = 'https://example.invalid/tonatiuh/v0.5.0/', docs = 'https://example.invalid/owner/tonatiuh/blob/v0.5.0/';
  it('with the site base, the site page; without it, the doc in the repository (docsBase); with neither, no link', () => {
    expect(helpUrl({ siteBase: site, docsBase: docs }, '/cameras', 'es')).toBe(`${site}es/usuario.html#5-las-c%C3%A1maras`);
    expect(helpUrl({ siteBase: site }, '/settings/users', 'en')).toBe(`${site}user.html#7-accounts-and-roles`);
    expect(helpUrl({ docsBase: docs }, '/cameras', 'es')).toBe(`${docs}docs/es/usuario.md#5-las-c%C3%A1maras`);
    expect(helpUrl({ docsBase: docs }, '/devices', 'en')).toBe(`${docs}docs/devices/README.md`);
    expect(helpUrl({}, '/', 'en')).toBeNull();
    expect(helpUrl({ siteBase: 'not a url' }, '/', 'en')).toBeNull();
    expect(helpUrl({ siteBase: 'javascript:alert(1)//', docsBase: docs }, '/', 'en')).toBe(`${docs}docs/user.md#3-home-and-on-your-network`);
  });
  it('W8: with both bases, a second link to the doc in the repository (a fork may have no site); with one or none, no second link', () => {
    expect(repoHelpUrl({ siteBase: site, docsBase: docs }, '/cameras', 'es')).toBe(`${docs}docs/es/usuario.md#5-las-c%C3%A1maras`);
    expect(repoHelpUrl({ docsBase: docs }, '/cameras', 'es')).toBeNull(); // Help itself already goes there
    expect(repoHelpUrl({ siteBase: site }, '/cameras', 'es')).toBeNull();
    expect(repoHelpUrl({}, '/cameras', 'es')).toBeNull();
  });
  it('catalog guides: the site page with the site base, the repository doc without it', () => {
    expect(guideLink({ siteBase: site, docsBase: docs }, 'docs/devices/cameras.md#tapo', 'es')).toBe(`${site}es/devices/cameras.html#tapo`);
    expect(guideLink({ siteBase: site }, 'docs/devices/README.md', 'en')).toBe(`${site}devices/index.html`);
    expect(guideLink({ docsBase: docs }, 'docs/devices/cameras.md#tapo', 'es')).toBe(`${docs}docs/es/devices/cameras.md#tapo`);
    expect(guideLink({}, 'docs/devices/cameras.md', 'en')).toBeNull();
  });
  it('W8: every catalog guide, in both languages: the site with siteBase, the repository without it, and with both also a link to the repository', () => {
    const guides = [GENERIC_GUIDE, ...new Set(Object.values((YAML.parse(readFileSync('../contract/devices.yaml', 'utf8')) as { devices: Record<string, { guide: string }> }).devices).map((e) => e.guide))];
    expect(guides.length).toBeGreaterThan(10);
    for (const g of guides)
      for (const lang of ['en', 'es']) {
        const page = sitePage(g.replace(/^docs\//, ''), lang), repo = `${docs}${lang === 'es' ? g.replace(/^docs\//, 'docs/es/') : g}`.replace(/#.*/, '');
        const anchor = g.includes('#') ? `#${g.split('#')[1]}` : '';
        expect(existsSync(`../${repo.slice(docs.length)}`), repo).toBe(true);
        expect(guideLink({ siteBase: site, docsBase: docs }, g, lang), g).toBe(`${site}${page}`);
        expect(guideLink({ siteBase: site }, g, lang), g).toBe(`${site}${page}`);
        expect(guideLink({ docsBase: docs }, g, lang), g).toBe(repo + anchor); // no site: the repository
        expect(repoGuideLink({ siteBase: site, docsBase: docs }, g, lang), g).toBe(repo + anchor); // a fork may have no site
        expect(repoGuideLink({ docsBase: docs }, g, lang), g).toBeNull(); // the guide link already goes there
        expect(repoGuideLink({ siteBase: site }, g, lang), g).toBeNull();
        expect(guideLink({}, g, lang)).toBeNull();
      }
  });
  it('W9: every link to the online docs says it needs internet (an offline Pi opens a page that cannot load), in en and es', () => {
    for (const [lang, common, devices, words] of [['en', enCommon, enDevices, 'needs internet'], ['es', esCommon, esDevices, 'necesita internet']] as const)
      for (const [key, text] of [['common.help', common.help], ['common.docsInRepository', common.docsInRepository], ['devices.genericGuide', devices.genericGuide], ['devices.guideInRepository', devices.guideInRepository], ['devices.fullGuide', devices.fullGuide]])
        expect(text, `${lang} ${key}`).toContain(words);
  });
});
