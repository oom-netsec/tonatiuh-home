<script lang="ts">
  // El orden de los paneles y cuál abre al entrar: se guardan juntos.
  import { di } from '#lib/idioma/idioma.svelte';
  import { api, Falla, pedir, type E } from '#lib/api/cliente';
  import Icono from '#lib/componentes/Icono.svelte';
  let { d, alGuardar, alCerrar }: { d: E['Paneles']; alGuardar: () => Promise<void>; alCerrar: () => void } = $props();
  // svelte-ignore state_referenced_locally (se monta al abrir)
  let l = $state.raw(d.paneles.map((p) => ({ id: p.id, nombre: p.nombre }))), abre = $state<string>(d.abre ?? ''), error = $state(''), dicho = $state('');
  function sube(i: number, n: number) { const j = i + n; if (j < 0 || j >= l.length) return; const x = [...l]; [x[i], x[j]] = [x[j]!, x[i]!]; l = x; dicho = di('paneles.quedoEn', { nombre: x[j]!.nombre, lugar: j + 1, de: x.length }); }
  async function guarda(ev: SubmitEvent) {
    ev.preventDefault();
    try { await pedir(api.PUT('/paneles/orden', { body: { orden: l.map((p) => p.id), abre: abre || null } })); await alGuardar(); alCerrar(); } catch (f) { error = f instanceof Falla ? f.message : di('comun.algoFallo'); }
  }
</script>

<form onsubmit={guarda}>
  <fieldset><legend>{di('paneles.abreAlEntrar')}</legend><label class="casilla"><input type="radio" bind:group={abre} value="" /> {di('comun.casa')}</label>
    <ol>{#each l as p, i (p.id)}<li><label class="casilla crece"><input type="radio" bind:group={abre} value={p.id} /> {p.nombre}</label><button type="button" class="boton chico icono plano" disabled={!i} aria-label={di('paneles.antesDe', { nombre: p.nombre })} onclick={() => sube(i, -1)}><Icono n="arriba" t={16} /></button><button type="button" class="boton chico icono plano" disabled={i === l.length - 1} aria-label={di('paneles.despuesDe', { nombre: p.nombre })} onclick={() => sube(i, 1)}><Icono n="abajo" t={16} /></button></li>{/each}</ol></fieldset>
  <p class="solo-lector" role="status">{dicho}</p>
  {#if error}<p class="error-campo" role="alert">{error}</p>{/if}
  <div class="pie-dialogo"><button type="button" class="boton plano" onclick={alCerrar}>{di('comun.cancelar')}</button><button class="boton principal">{di('paneles.guardar')}</button></div>
</form>

<style>fieldset { margin: 0; padding: 0; border: 0; } legend { color: var(--t2); font-size: 0.85rem; } ol { margin: 0; padding: 0; list-style: none; } li { display: flex; align-items: center; gap: 0.3rem; border-bottom: 1px solid var(--filo); }</style>
