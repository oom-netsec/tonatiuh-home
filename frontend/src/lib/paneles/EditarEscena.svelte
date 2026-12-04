<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import { api, pedir, type E } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  import { ICONO_ESCENA } from './tipos';
  let { escena, alGuardar, alCerrar }: { escena: E['Escena'] | null; alGuardar: (e: E['Escena'] | null) => void; alCerrar: () => void } = $props();
  // svelte-ignore state_referenced_locally (se monta al abrir)
  let si = $state(!!escena), tema = $state<string>(escena?.tema ?? ''), icono = $state<E['Escena']['icono']>(escena?.icono ?? 'luna'), cams = $state<string[]>([...(escena?.camaras ?? [])]);
  const r = usar('camaras', () => pedir(api.GET('/camaras')), 'inventario');
</script>

<form onsubmit={(e) => { e.preventDefault(); alGuardar(si ? { tema: (tema || null) as E['Escena']['tema'], camaras: $state.snapshot(cams), icono } : null); }}>
  <p class="tenue">{di('paneles.escenaNota')}</p>
  <label class="casilla"><input type="checkbox" bind:checked={si} /> {di('paneles.esEscena')}</label>
  {#if si}
    <label class="etiqueta">{di('paneles.temaEscena')}<select class="campo" bind:value={tema}><option value="">{di('paneles.temaDeSiempre')}</option><option value="oro">{di('comun.oro')}</option><option value="marfil">{di('comun.marfil')}</option></select></label>
    <label class="etiqueta">{di('paneles.icono')}<select class="campo" bind:value={icono}>{#each Object.entries(ICONO_ESCENA) as [k, n] (k)}<option value={k}>{n()}</option>{/each}</select></label>
    <fieldset><legend>{di('paneles.camarasEscena')}</legend>{#each r.datos ?? [] as c (c.id)}<label class="casilla"><input type="checkbox" bind:group={cams} value={c.id} disabled={!cams.includes(c.id) && cams.length >= 16} /> {c.nombre}</label>{/each}</fieldset>
  {/if}
  <div class="pie-dialogo"><button type="button" class="boton plano" onclick={alCerrar}>{di('comun.cancelar')}</button><button class="boton principal">{di('paneles.listo')}</button></div>
</form>

<style>form { display: grid; gap: 1rem; } fieldset { margin: 0; padding: 0; border: 0; } legend { color: var(--t2); font-size: 0.85rem; }</style>
