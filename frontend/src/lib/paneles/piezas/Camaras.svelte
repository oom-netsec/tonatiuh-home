<script lang="ts">
  // En Base, cada cámara espera a que la toquen, o a una escena que la encienda. En los demás niveles, las que están a la vista, hasta el tope.
  import { di } from '#lib/idioma/idioma.svelte';
  import { api, pedir } from '#lib/api/cliente';
  import type { Turnos } from '#lib/camaras/turnos.svelte';
  import { escena } from '#lib/estado/escena.svelte';
  import { nivel } from '#lib/estado/nivel.svelte';
  import { usar } from '#lib/estado/recurso.svelte';
  import { SvelteMap } from 'svelte/reactivity';
  import Camara from '#lib/camaras/Camara.svelte';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  let { ids, turnos }: { ids: string[]; turnos: Turnos } = $props();
  const r = usar('camaras', () => pedir(api.GET('/camaras')), 'inventario');
  const unicas = $derived([...new Set(ids)]); // repetidas tronarían la vista
  const tocada = new SvelteMap<string, boolean>();
  const enVivo = (id: string) => tocada.get(id) ?? (escena.camaras.has(id) || nivel.actual !== 'base');
</script>

<Cargar {r} forma="tarjetas" filas={1}>
  {#snippet children(l)}
    <div class="cams" class:sola={unicas.length === 1}>
      {#each unicas as id (id)}{@const c = l.find((x) => x.id === id)}
        {#if c}<Camara {c} enVivo={enVivo(id)} {turnos} llena alTocar={() => tocada.set(id, !enVivo(id))} dice={enVivo(id) ? di('paneles.apagarCamara', { nombre: c.nombre }) : di('paneles.encenderCamara', { nombre: c.nombre })} />
        {:else}<p class="apunte"><Icono n="desconocido" t={16} /> {di('paneles.camaraNoExiste')}</p>{/if}
      {/each}
    </div>
  {/snippet}
</Cargar>

<style>.cams { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 11rem), 1fr)); grid-auto-rows: 1fr; gap: 0.6rem; height: 100%; } .sola { grid-template-columns: 1fr; }</style>
