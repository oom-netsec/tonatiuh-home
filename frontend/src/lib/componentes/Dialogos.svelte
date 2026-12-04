<script lang="ts">
  // Los dos diálogos que comparten todas las vistas: PIN y confirmación. El PIN nunca se guarda: se borra al cerrar.
  import { di } from '#lib/idioma/idioma.svelte';
  import { Falla } from '#lib/api/cliente';
  import { ui } from '#lib/estado/ui.svelte';
  import Dialogo from './Dialogo.svelte';
  import Icono from './Icono.svelte';

  let pin = $state(''), valor = $state(''), entiendo = $state(false), error = $state(''), aviso = $state<string | null>(null), enVuelo = $state.raw<object | null>(null), confirmando = $state.raw<object | null>(null);
  const p = $derived(ui.pin), ocupado = $derived(!!p && enVuelo === p), bloqueo = $derived(ocupado ? null : (p?.bloqueo?.() ?? null));
  let escrito = $state('');
  $effect(() => { void ui.confirma; escrito = ''; });
  $effect(() => {
    valor = p?.campo?.valor ?? '';
    aviso = p?.aviso ?? null;
    pin = error = '';
    entiendo = false;
  });

  async function aceptar(e: SubmitEvent) {
    e.preventDefault();
    const mio = p, suyo = () => ui.pin === mio; // se pudo cerrar mientras, o abrir otro
    if (!mio || ocupado || bloqueo) return;
    if (aviso && !entiendo) { error = di('comun.marcaEntiendoContinuar'); return; }
    if (mio.campo?.patron && !mio.campo.patron.test(valor)) { error = mio.campo.ayuda ?? di('comun.eseValorValido'); return; }
    enVuelo = mio;
    error = '';
    try {
      await mio.hacer(pin, entiendo, valor);
      if (suyo()) ui.pin = null;
    } catch (f) {
      if (!suyo()) ui.fallo(f);
      else if (f instanceof Falla && f.estado === 428) { aviso = f.message; error = di('comun.leeAvisoMarcaloContinuar'); }
      else error = f instanceof Falla ? f.message : di('comun.algoFallo');
    } finally {
      if (enVuelo === mio) enVuelo = null;
      if (suyo()) pin = '';
    }
  }

  async function confirmar() {
    const c = ui.confirma;
    if (!c || confirmando === c) return;
    confirmando = c;
    try { await c.hacer(escrito); if (ui.confirma === c) ui.confirma = null; } catch (f) { if (ui.confirma === c) error = f instanceof Falla ? f.message : di('comun.algoFallo'); else ui.fallo(f); } finally { if (confirmando === c) confirmando = null; }
  }
</script>

<Dialogo abierto={!!p} titulo={p?.titulo ?? ''} alCerrar={() => (ui.pin = null)}>
  <form onsubmit={aceptar}>
    <p class="tenue">{p?.texto}</p>
    {#if p?.campo}
      <label class="etiqueta">{p.campo.etiqueta}
        {#if p.campo.tipo === 'lista'}<select class="campo" bind:value={valor}>{#each p.campo.opciones ?? [] as o (o)}<option>{o}</option>{/each}</select>
        {:else}<input class="campo" bind:value={valor} maxlength={p.campo.max} />{/if}
        {#if p.campo.ayuda}<span>{p.campo.ayuda}</span>{/if}
      </label>
    {/if}
    {#if aviso}
      <p class="aviso-dialogo">{aviso}</p>
      <label class="casilla"><input type="checkbox" bind:checked={entiendo} /> {di('comun.entiendoCae')}</label>
    {/if}
    <label class="etiqueta">{di('comun.pin')} <input class="campo pin" type="password" inputmode="numeric" autocomplete="off" bind:value={pin} required /></label>
    {#if bloqueo}<p class="bloqueo fila" role="status" id="bloqueo-pin"><Icono n="reloj" t={18} /> {bloqueo}</p>{:else if error}<p class="error-campo" role="alert">{error}</p>{/if}
    <div class="pie-dialogo">
      <button type="button" class="boton plano" onclick={() => (ui.pin = null)}>{di('comun.cancelar')}</button>
      <button class="boton {p?.peligro ? 'peligro' : 'principal'}" disabled={ocupado || !pin || !!bloqueo} aria-describedby={bloqueo ? 'bloqueo-pin' : undefined}>{ocupado ? di('comun.mandando') : p?.boton}</button>
    </div>
  </form>
</Dialogo>

<Dialogo abierto={!!ui.confirma} titulo={ui.confirma?.titulo ?? ''} alCerrar={() => { ui.confirma = null; error = ''; }}>
  <p class="tenue">{ui.confirma?.texto}</p>
  {#if ui.confirma?.escribir}<label class="etiqueta">{di('comun.escribeContinuar', { escribir: ui.confirma.escribir })} <input class="campo" bind:value={escrito} autocomplete="off" spellcheck="false" /></label>{/if}
  {#if error}<p class="error-campo" role="alert">{error}</p>{/if}
  <div class="pie-dialogo">
    <button class="boton plano" onclick={() => (ui.confirma = null)}>{di('comun.cancelar')}</button>
    <button class="boton {ui.confirma?.peligro ? 'peligro' : 'principal'}" disabled={(!!confirmando && confirmando === ui.confirma) || (!!ui.confirma?.escribir && escrito !== ui.confirma.escribir)} onclick={confirmar}>{ui.confirma?.boton}</button>
  </div>
</Dialogo>

<Dialogo abierto={!!ui.resultado} titulo={ui.resultado?.titulo ?? ''} alCerrar={() => (ui.resultado = null)} ancho="32rem">
  <ul class="resultado">{#each ui.resultado?.lineas ?? [] as l (l.texto)}<li><Icono n={l.ok ? 'ok' : 'aviso'} t={18} /> {l.texto}</li>{/each}</ul>
  <div class="pie-dialogo"><button class="boton principal" onclick={() => (ui.resultado = null)}>{di('comun.cerrar')}</button></div>
</Dialogo>

<style>
  .resultado li { display: flex; align-items: center; gap: 0.8rem; padding: 0.7rem 0; border-bottom: 1px solid var(--filo); font-size: 1.05rem; }

  form { display: grid; gap: 1rem; }
  form p { margin: 0; }
  .aviso-dialogo { padding: 0.8rem 0 0.8rem 1rem; border-left: 2px solid var(--aviso); color: var(--t1); }
  .bloqueo { color: var(--t1); }
  .pin { letter-spacing: 0.4em; font-family: var(--titulos); font-size: 1.3rem; }
</style>
