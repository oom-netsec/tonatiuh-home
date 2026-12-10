// The core sends units and states as English values; each language says them in its own words.
import { describe, expect, it } from 'vitest';
import inBase from '../../src/lib/language/en/base';
import inRest from '../../src/lib/language/en/rest';
import isBase from '../../src/lib/language/es/base';
import isRest from '../../src/lib/language/es/rest';
import { language } from '../../src/lib/language/language.svelte';
import { value } from '../../src/lib/language/values';

describe('values from the core', () => {
  it('the discards unit is said in each language', () => {
    language.set('es', { ...isBase, ...isRest });
    expect(value('packets/h')).toBe('paquetes/h');
    language.set('en', { ...inBase, ...inRest });
    expect(value('packets/h')).toBe('packets/h');
  });
});
