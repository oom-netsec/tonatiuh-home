// Las pruebas de unidad leen el español, sin bajar nada.
import { idioma } from '../../src/lib/idioma/idioma.svelte';
import base from '../../src/lib/idioma/es/base';
import resto from '../../src/lib/idioma/es/resto';

idioma.poner('es', { ...base, ...resto });

// La geometría llega con la sesión: aquí, de la misma casa que usa el simulador.
import { ponerCasa } from '../../src/lib/casa/iso';
import { maqueta } from '../../simulador/casa.mjs';

ponerCasa(maqueta('../legado/casa-panel/tools/red/casa.yaml'));
