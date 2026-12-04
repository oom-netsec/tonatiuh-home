<script lang="ts">
  // Lo que contestó a WS-Discovery en la LAN (contrato 1.13). Solo propone: nada entra al inventario hasta darla de alta.
  import { di } from '#lib/idioma/idioma.svelte';
  import { api, Falla, pedir, type E } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  import { hace } from '#lib/formato';
  import Icono from '#lib/componentes/Icono.svelte';
  let { alUsar }: { alUsar: (c: E['CamaraDescubierta']) => void } = $props();
  const r = usar('camaras-descubiertas', () => pedir(api.GET('/camaras/descubiertas')), 'inventario');
  let buscando = $state(false), dice = $state('');
  async function buscar() {
    buscando = true; dice = '';
    try { r.datos = await pedir(api.POST('/camaras/descubrir')); } catch (f) { dice = f instanceof Falla ? f.message : di('equipos.algoFallo'); } finally { buscando = false; }
  }
</script>

<section class="red" aria-labelledby="camaras-red">
  <div class="cabeza"><h3 id="camaras-red">{di('equipos.camarasRed')}</h3><button class="boton chico" disabled={buscando} onclick={buscar}><Icono n="buscar" t={16} /> {buscando ? di('equipos.buscandoCamaras') : di('equipos.buscarCamaras')}</button></div>
  <p class="tenue">{di('equipos.camarasRedNota')}</p>
  <p role="status" class="t-aviso">{dice}</p>
  {#if r.datos?.datos.length}
    <ul>
      {#each r.datos.datos as c (c.ip)}
        <li>
          <div><b>{c.nombre ?? c.hardware ?? c.ip}</b><span class="tenue mono">{c.ip}{c.mac ? ` · ${c.mac}` : ''}</span><span class="tenue">{[c.hardware, hace(c.visto)].filter(Boolean).join(' · ')}</span></div>
          {#if c.equipo}<a class="enlace" href="/equipos/{c.equipo}">{di('equipos.yaInventario')}</a>{:else}<button class="boton chico" onclick={() => alUsar(c)}>{di('equipos.usarCamara')}</button>{/if}
        </li>
      {/each}
    </ul>
  {:else if r.datos}<p class="vacio">{di('equipos.nadaDescubierto')}</p>{:else if r.error}<p class="vacio">{r.error.message}</p>{/if}
</section>

<style>
  .red { margin: 0 0 1.8rem; } .cabeza { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 0.6rem; } h3 { font: 400 1.2rem var(--titulos); margin: 0; }
  p[role='status']:empty { display: none; }
  ul { list-style: none; margin: 0.8rem 0 0; padding: 0; display: grid; gap: 0.5rem; }
  li { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: 0.6rem; padding: 0.7rem 0.9rem; border: 1px solid var(--filo); border-radius: var(--corte); }
  li div { display: grid; gap: 0.15rem; min-width: 0; } li span { overflow-wrap: anywhere; }
</style>
