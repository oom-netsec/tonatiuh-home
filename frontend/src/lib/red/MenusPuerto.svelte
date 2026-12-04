<script lang="ts">
  // Los dos menús de un puerto. Siempre completos: lo que no aplica dice por qué.
  import { di } from '#lib/idioma/idioma.svelte';
  import { goto } from '$app/navigation';
  import { page } from '$app/state';
  import { deSw, elegido, llave } from './switches';
  import { api, pedir, type E } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  import Menu, { type Opcion } from '#lib/componentes/Menu.svelte';
  import { PLANTILLA } from '#lib/estado/curso.svelte';
  import { CONFIGS, enDuda, pedirAccion, porQueNo, RAPIDAS, TEXTO, type Nombre } from './acciones';
  import { rutaProgramar } from './programados';
  import { PLANTILLAS, rutaPlantilla } from './plantillas';
  let { p, sw, disponible, sinLista }: { p: E['Puerto']; sw: E['Switch']; disponible?: E['AccionDisponible']; sinLista?: string } = $props();
  // svelte-ignore state_referenced_locally (el puerto no cambia: se vuelve a armar por puerto)
  const puerto = p.puerto, clave = elegido(page.url), r = usar(llave(`plantillas:${puerto}`, clave), () => pedir(api.GET('/red/switch/puertos/{puerto}/plantillas', { params: { path: { puerto }, query: deSw(clave) } })), 'planes');
  const opciones = (l: readonly Nombre[]): Opcion[] => l.map((a) => ({ id: a, nombre: TEXTO[a].nombre, nota: enDuda(a, disponible) ?? TEXTO[a].que, peligro: TEXTO[a].peligro, no: porQueNo(a, disponible, sinLista), hacer: () => pedirAccion(a, p, sw, disponible, clave) }));
  // Una plantilla solo abre su simulacro: se puede aunque corra otra cosa.
  const plantillas = $derived(PLANTILLAS.map((id): Opcion => {
    const x = r.datos?.plantillas.find((y) => y.id === id);
    return { id, nombre: x?.nombre ?? PLANTILLA[id](), nota: di('red.simulaAntes'), no: x ? x.motivoNo : (r.error?.message ?? di('red.noSeSabeQue')), hacer: () => void goto(rutaPlantilla(puerto, id, clave)) };
  }));
</script>

<Menu nombre={di('red.accionesRapidas')} opciones={opciones(RAPIDAS)} />
<Menu nombre={di('red.configs')} opciones={[...opciones(CONFIGS), ...plantillas, { id: 'programar', nombre: di('red.programarMenu'), nota: di('red.programarNota'), no: disponible ? (disponible.programables?.length ? null : (disponible.noProgramable ?? di('red.switchNoPermite'))) : (sinLista ?? di('red.noSeSabeQue')), hacer: () => void goto(rutaProgramar(puerto, clave)) }]} />
