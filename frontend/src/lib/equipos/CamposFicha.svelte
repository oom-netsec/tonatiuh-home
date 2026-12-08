<script lang="ts">
  // Los campos de la ficha al editar. Vacío = sin poner.
  import { di } from '#lib/idioma/idioma.svelte';
  import type { E } from '#lib/api/cliente';
  import { usarEquipos } from '#lib/estado/lecturas';
  import Icono from '#lib/componentes/Icono.svelte';
  import { agregar, etiquetasDe, igual } from './ficha';
  interface F { serie: string; softwareSO: string; softwareVersion: string; compra: string; garantia: string; etiquetas: string[]; documentos: E['Documento'][] }
  let { f = $bindable() }: { f: F } = $props();
  const eq = usarEquipos(), id = $props.id();
  let nueva = $state(''), dicho = $state('');
  const sugeridas = $derived(etiquetasDe(eq.datos ?? []).filter((x) => !f.etiquetas.some((t) => igual(t) === igual(x.etiqueta))));
  function pon() { const t = nueva.trim(), l = agregar(f.etiquetas, t); if (l !== f.etiquetas) { f.etiquetas = l; dicho = di('equipos.etiquetaPuesta', { etiqueta: t }); } nueva = ''; }
  function saca(t: string) { f.etiquetas = f.etiquetas.filter((x) => x !== t); dicho = di('equipos.etiquetaQuitada', { etiqueta: t }); }
  function tecla(e: KeyboardEvent) {
    if (e.isComposing) return;
    if ((e.key === 'Enter' || e.key === ',') && nueva.trim()) { e.preventDefault(); pon(); }
    else if (e.key === 'Enter' || e.key === ',') e.preventDefault(); // que Enter no guarde todo
    else if (e.key === 'Backspace' && !nueva && f.etiquetas.length) saca(f.etiquetas.at(-1)!);
  }
</script>

<fieldset>
  <legend>{di('equipos.fichaCampos')}</legend>
  <div class="campos">
    <label class="etiqueta">{di('comun.version')} <input class="campo" bind:value={f.softwareVersion} maxlength="64" autocomplete="off" /></label>
    <label class="etiqueta">{di('comun.sistema')} <input class="campo" bind:value={f.softwareSO} maxlength="64" autocomplete="off" /></label>
    <label class="etiqueta">{di('comun.serie')} <input class="campo mono" bind:value={f.serie} maxlength="64" autocomplete="off" spellcheck="false" /></label>
    <span></span>
    <label class="etiqueta">{di('equipos.diaCompra')} <input class="campo" type="date" bind:value={f.compra} max={f.garantia || undefined} /></label>
    <label class="etiqueta">{di('equipos.diaGarantia')} <input class="campo" type="date" bind:value={f.garantia} min={f.compra || undefined} /></label>
    <div class="ancho">
      <label class="etiqueta" for="{id}-e">{di('equipos.agregaEtiqueta')}</label>
      {#if f.etiquetas.length}<ul class="fila">{#each f.etiquetas as t, ti (ti)}<li class="chip">{t}<button type="button" aria-label={di('equipos.quitarEtiqueta', { etiqueta: t })} onclick={() => saca(t)}><Icono n="cerrar" t={14} /></button></li>{/each}</ul>{/if}
      <input class="campo" id="{id}-e" bind:value={nueva} maxlength="24" list="{id}-l" autocomplete="off" aria-describedby="{id}-a" onkeydown={tecla} onblur={pon} disabled={f.etiquetas.length >= 12} />
      <datalist id="{id}-l">{#each sugeridas as x (x.etiqueta)}<option value={x.etiqueta}></option>{/each}</datalist>
      <p class="nota" id="{id}-a">{di('equipos.etiquetaAyuda')}</p>
      <span class="solo-lector" role="status">{dicho}</span>
    </div>
    <div class="ancho">
      <p class="etiqueta">{di('equipos.documentos')}</p>
      {#each f.documentos as d, i (i)}<div class="doc">
        <label class="etiqueta">{di('equipos.docTitulo')} <input class="campo" bind:value={d.titulo} maxlength="60" autocomplete="off" /></label>
        <label class="etiqueta">{di('equipos.docTipo')} <select class="campo" bind:value={d.tipo}><option value="enlace">{di('equipos.docEnlace')}</option><option value="nota">{di('equipos.docNota')}</option></select></label>
        <button type="button" class="boton icono plano" aria-label={di('equipos.quitarDocumento', { titulo: d.titulo || di('equipos.docEnlace') })} onclick={() => f.documentos.splice(i, 1)}><Icono n="basura" t={18} /></button>
        <label class="etiqueta valor">{d.tipo === 'enlace' ? di('equipos.docEnlace') : di('equipos.docNota')} {#if d.tipo === 'enlace'}<input class="campo" bind:value={d.valor} maxlength="1000" inputmode="url" autocapitalize="none" spellcheck="false" />{:else}<textarea class="campo" rows="2" bind:value={d.valor} maxlength="1000"></textarea>{/if}</label>
      </div>{/each}
      <button type="button" class="boton chico" disabled={f.documentos.length >= 10} onclick={() => f.documentos.push({ titulo: '', tipo: 'enlace', valor: '' })}><Icono n="mas" t={16} /> {di('equipos.agregarDocumento')}</button>
    </div>
  </div>
</fieldset>

<style>
  fieldset { margin: 0.6rem 0 1.2rem; padding: 1rem 0 0; border: 0; border-top: 1px solid var(--filo); } legend { float: left; width: 100%; font: 500 1.02rem var(--titulos); margin-bottom: 0.8rem; } .campos { clear: both; display: grid; grid-template-columns: 1fr 1fr; gap: 1rem 1.4rem; } .ancho { grid-column: 1 / -1; min-width: 0; } .ancho > .etiqueta { margin: 0 0 0.4rem; }
  ul { gap: 0.4rem; margin-bottom: 0.5rem; } .chip { white-space: normal; } .chip button { display: grid; place-items: center; width: 1.75rem; height: 1.75rem; margin-right: -0.5rem; border: 0; background: none; color: inherit; cursor: pointer; } .nota { margin: 0.4rem 0 0; font-size: 0.82rem; color: var(--t3); }
  .doc { display: grid; grid-template-columns: 1.6fr 1fr auto; align-items: end; gap: 0.6rem 0.8rem; margin-bottom: 1rem; padding-bottom: 1rem; border-bottom: 1px solid var(--filo); } .valor { grid-column: 1 / -1; }
  @media (max-width: 560px) { .campos { grid-template-columns: minmax(0, 1fr); } .campos > span { display: none; } .doc { grid-template-columns: 1fr auto; } .doc > .etiqueta:nth-child(2) { grid-column: 1; grid-row: 2; } }
</style>
