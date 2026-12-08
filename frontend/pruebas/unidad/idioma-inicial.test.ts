// English is the canonical language (0.3): with no saved choice, the panel starts in English unless the browser asks for Spanish.
import { describe, expect, it } from 'vitest';
import { idiomaInicial } from '../../src/lib/idioma/idioma.svelte';

describe('starting language', () => {
  it('a saved choice always wins', () => {
    expect(idiomaInicial('es', 'en-US')).toBe('es');
    expect(idiomaInicial('en', 'es-MX')).toBe('en');
  });
  it('without one: Spanish only if the browser asks for it', () => {
    expect(idiomaInicial(null, 'es')).toBe('es');
    expect(idiomaInicial(null, 'es-419')).toBe('es');
    expect(idiomaInicial(null, 'ES-mx')).toBe('es');
    expect(idiomaInicial(null, 'en-GB')).toBe('en');
    expect(idiomaInicial(null, 'fr-FR')).toBe('en');
    expect(idiomaInicial(null, 'estonian-made-up')).toBe('en');
    expect(idiomaInicial(null, undefined)).toBe('en');
  });
  it('a stored value that is not a language is ignored', () => { expect(idiomaInicial('xx', 'es-AR')).toBe('es'); expect(idiomaInicial('xx', 'de')).toBe('en'); });
});
