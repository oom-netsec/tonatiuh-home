// English is the canonical language (0.3): with no saved choice, the panel starts in English unless the browser asks for Spanish.
import { describe, expect, it } from 'vitest';
import { initialLanguage } from '../../src/lib/language/language.svelte';

describe('starting language', () => {
  it('a saved choice always wins', () => {
    expect(initialLanguage('es', 'en-US')).toBe('es');
    expect(initialLanguage('en', 'es-MX')).toBe('en');
  });
  it('without one: Spanish only if the browser asks for it', () => {
    expect(initialLanguage(null, 'es')).toBe('es');
    expect(initialLanguage(null, 'es-419')).toBe('es');
    expect(initialLanguage(null, 'ES-mx')).toBe('es');
    expect(initialLanguage(null, 'en-GB')).toBe('en');
    expect(initialLanguage(null, 'fr-FR')).toBe('en');
    expect(initialLanguage(null, 'estonian-made-up')).toBe('en');
    expect(initialLanguage(null, undefined)).toBe('en');
  });
  it('a stored value that is not a language is ignored', () => { expect(initialLanguage('xx', 'es-AR')).toBe('es'); expect(initialLanguage('xx', 'from')).toBe('en'); });
});
