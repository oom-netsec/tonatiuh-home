<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import { goto } from '$app/navigation';
  import { api, Falla, pedir, type E } from '#lib/api/cliente';
  import { refrescar } from '#lib/estado/recurso.svelte';
  import { ui } from '#lib/estado/ui.svelte';
  import Dialogo from '#lib/componentes/Dialogo.svelte';
  import { untrack } from 'svelte';
  let { viejo = null, mac = '', equipos, porAprobar = [], alCerrar }: { viejo?: string | null; mac?: string; equipos: E['Equipo'][]; porAprobar?: E['PorAprobar'][]; alCerrar: () => void } = $props();
  let v = $state(untrack(() => viejo ?? '')), m = $state(untrack(() => mac)), plan = $state.raw<E['Plan'] | null>(null), error = $state(''), ocupado = $state(false);
  const bien = $derived(/^[0-9a-f]{2}(:[0-9a-f]{2}){5}$/.test(m.trim().toLowerCase()));
  async function ver() {
    error = '';
    try { plan = await pedir(api.GET('/equipos/reemplazo', { params: { query: { viejo: v, mac: m.trim().toLowerCase() } } })); } catch (f) { error = f instanceof Falla ? f.message : di('equipos.algoFallo'); }
  }
  async function hacer() {
    ocupado = true;
    error = '';
    try {
      const e = await pedir(api.POST('/equipos/reemplazo', { body: { viejo: v, mac: m.trim().toLowerCase() } }));
      refrescar('inventario');
      ui.avisar(di('equipos.quedoReemplazado', { nombre: e.nombre }));
      alCerrar();
      void goto(`/equipos/${e.id}`);
    } catch (f) { error = f instanceof Falla ? f.message : di('equipos.algoFallo'); } finally { ocupado = false; }
  }
</script>

<Dialogo abierto titulo={di('equipos.reemplazarEquipo')} {alCerrar} ancho="38rem">
  <div class="cuerpo">
    <label class="etiqueta">{di('equipos.equipoSale')} <select class="campo" bind:value={v} disabled={!!viejo} onchange={() => (plan = null)}><option value="" disabled>{di('equipos.elige')}</option>{#each equipos.filter((e) => e.etapa !== 'retirado') as e (e.id)}<option value={e.id}>{e.nombre}</option>{/each}</select></label>
    <label class="etiqueta">{di('equipos.macEquipoNuevo')} <input class="campo mono" bind:value={m} list="macs-nuevas" placeholder="00:00:5e:00:53:…" spellcheck="false" disabled={!!mac} oninput={() => (plan = null)} /></label>
    <datalist id="macs-nuevas">{#each porAprobar as x (x.mac)}<option value={x.mac}>{di('equipos.en', { fabricante: x.fabricante, donde: x.donde })}</option>{/each}</datalist>
    {#if plan}
      <div class="plan llega">
        <h3>{di('equipos.hereda', { nombre: plan.nombre })}</h3><p class="tenue">{plan.hereda.join(', ')}.</p>
        <h3>{di('equipos.faltaMano')}</h3><ol>{#each plan.pasos as p, pi (pi)}<li>{p}</li>{:else}<li>{di('equipos.nada')}</li>{/each}</ol>
      </div>
    {/if}
    {#if error}<p class="error-campo" role="alert">{error}</p>{/if}
    <div class="pie-dialogo">
      <button class="boton plano" onclick={alCerrar}>{di('equipos.cancelar')}</button>
      {#if plan}<button class="boton principal" disabled={ocupado} onclick={hacer}>{di('equipos.reemplazar')}</button>{:else}<button class="boton principal" disabled={!v || !bien} onclick={ver}>{di('equipos.verPasaria')}</button>{/if}
    </div>
  </div>
</Dialogo>

<style>.cuerpo { display: grid; gap: 1.1rem; } .plan { display: grid; gap: 0.4rem; padding-top: 0.6rem; border-top: 1px solid var(--filo-fuerte); } ol { list-style: decimal; padding-left: 1.3rem; display: grid; gap: 0.35rem; }</style>
