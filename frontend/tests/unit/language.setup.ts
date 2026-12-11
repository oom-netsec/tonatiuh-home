// Unit tests read the Spanish, downloading nothing.
import { language } from '../../src/lib/language/language.svelte';
import base from '../../src/lib/language/es/base';
import rest from '../../src/lib/language/es/rest';

language.set('es', { ...base, ...rest });

// The geometry comes with the session: here, from the same house the simulator uses.
import { setHome } from '../../src/lib/home/iso';
import { layout } from '../../simulator/home.mjs';

setHome(layout('simulator/example-home.yaml'));
