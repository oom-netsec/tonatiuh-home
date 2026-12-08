<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import { api, pedir } from '#lib/api/cliente';
  import { nivel } from '#lib/estado/nivel.svelte';
  import { usar } from '#lib/estado/recurso.svelte';
    import Camara from '#lib/camaras/Camara.svelte';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  import Titulo from '#lib/componentes/Titulo.svelte';
  const r = usar('camaras', () => pedir(api.GET('/camaras')), 'inventario');
  // En Base, el mosaico espera: varios videos a la vez cansan a un aparato débil. Se enciende con un botón y se recuerda.
  const guardado = (() => { try { return localStorage.getItem('tonatiuh.camaras'); } catch { return null; } })();
  let elegido = $state<boolean | null>(guardado === null ? null : guardado === '1');
  const todas = $derived(elegido ?? nivel.actual !== 'base');
  function cambia() { elegido = !todas; try { localStorage.setItem('tonatiuh.camaras', elegido ? '1' : '0'); } catch { /* solo esta visita */ } }
  // Audit: the big view follows the camera by id, so a list that changes under it doesn't switch cameras.
  let elegidaId = $state<string | null>(null), d = $state<HTMLDialogElement>();
  const lista = $derived(r.datos ?? []), actual = $derived(lista.find((c) => c.id === elegidaId) ?? null), i = $derived(actual ? lista.indexOf(actual) : null);
  $effect(() => { if (!d) return; if (i !== null && !d.open) d.showModal(); if (i === null && d.open) d.close(); });
  const pasa = (n: number) => { if (i !== null && lista.length) elegidaId = lista[(i + n + lista.length) % lista.length]!.id; };
</script>

<Titulo titulo={di('camaras.camaras')} nota={r.datos ? di('camaras.camarasViendo', { n: lista.filter((c) => c.estado === 'ok').length, total: lista.length }) : undefined}>
  {#snippet acciones()}<button class="boton" aria-pressed={todas} onclick={cambia}><Icono n="camaras" t={18} /> {todas ? di('camaras.todasVivo') : di('camaras.encenderTodas')}</button>{/snippet}
</Titulo>
<Cargar {r} forma="tarjetas" vacio={di('camaras.hayCamarasInventario')}>
  {#snippet children(l)}<div class="mosaico">{#each l as c (c.id)}<Camara {c} enVivo={todas && i === null} alTocar={() => (elegidaId = c.id)} />{/each}</div>{/snippet}
</Cargar>

<dialog class="cine" bind:this={d} aria-label={actual?.nombre ?? di('camaras.camara')} onclose={() => (elegidaId = null)} onkeydown={(e) => { if (e.key === 'ArrowRight') pasa(1); else if (e.key === 'ArrowLeft') pasa(-1); }}>
  {#if actual}
    {#key actual.id}<Camara c={actual} enVivo grande />{/key}
    <div class="mandos">
      <button class="boton icono" aria-label={di('camaras.camaraAnterior')} onclick={() => pasa(-1)}><Icono n="atras" /></button>
      <button class="boton icono" aria-label={di('camaras.camaraSiguiente')} onclick={() => pasa(1)}><Icono n="flecha" /></button>
      <button class="boton icono" aria-label={di('camaras.pantallaCompleta')} onclick={() => (document.fullscreenElement ? document.exitFullscreen() : d?.requestFullscreen?.())}><Icono n="pantalla" /></button>
      <button class="boton icono" aria-label={di('camaras.cerrar')} onclick={() => (elegidaId = null)}><Icono n="cerrar" /></button>
    </div>
  {/if}
</dialog>

<style>
  .mosaico { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(100%, 24rem), 1fr)); gap: 2rem 1.4rem; }
  .cine { width: 100vw; height: 100dvh; max-width: none; max-height: none; padding: 1rem 1.2rem; border: 0; background: #040405; corner-shape: round; border-radius: 0; } .cine::backdrop { background: #040405; }
  .mandos { position: absolute; top: calc(1rem + env(safe-area-inset-top)); right: 1.2rem; display: flex; gap: 0.5rem; z-index: 3; } .mandos .boton { background: #08080a; }
</style>
