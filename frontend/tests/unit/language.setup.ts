// Las pruebas de unidad leen el español, sin bajar nada.
import { language } from '../../src/lib/language/language.svelte';
import base from '../../src/lib/language/es/base';
import rest from '../../src/lib/language/es/rest';

language.set('es', { ...base, ...rest });

// La geometría llega con la sesión: aquí, de la misma casa que usa el simulador.
import { setHome } from '../../src/lib/home/iso';
import { layout } from '../../simulator/home.mjs';

setHome(layout('simulator/example-home.yaml'));
