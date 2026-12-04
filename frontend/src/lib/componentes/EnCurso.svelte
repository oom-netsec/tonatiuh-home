<script lang="ts">
  // Lo que se le mandó a un equipo, en cualquier pantalla: mandando, en qué va, y cómo quedó.
  import { di } from '#lib/idioma/idioma.svelte';
  import { curso, nombrar, ocupa, pasoDe, resultado, type Fila } from '#lib/estado/curso.svelte';
  import { sesion } from '#lib/estado/sesion.svelte';
  import Icono from './Icono.svelte';
  let { pared = false }: { pared?: boolean } = $props();
  $effect(() => { curso.pared = pared; });
  // Los avisos flotantes se suben lo que mide: nunca se enciman.
  let alto = $state(0);
  $effect(() => { document.documentElement.style.setProperty('--franja', `${alto && alto + 10}px`); });

  const dura = (f: Fila) => f.cosa.duraS ?? 0;
  const paso = (f: Fila) => pasoDe(f.cosa);
  const tiempo = (f: Fila) => (!dura(f) ? di('comun.vanS', { lleva: f.lleva }) : f.lleva <= dura(f) ? di('comun.vanSUnos', { lleva: f.lleva, dura: dura(f) }) : di('comun.vanSTardaMas', { lleva: f.lleva }));
  const quien = (f: Fila) => (!f.cosa.quien || (f.cosa.quien === sesion.datos?.usuario && !('programada' in f.cosa && f.cosa.programada)) ? '' : f.cosa.quien === 'automático' ? di('comun.automatica') : 'programada' in f.cosa && f.cosa.programada ? di('comun.laProgramo', { quien: f.cosa.quien }) : di('comun.laMando', { quien: f.cosa.quien }));
  const otra = (f: Fila) => (!pared && ocupa(f.cosa) && !curso.motivo && sesion.puede('ejecutarAccion') ? (f.cosa.fase === 'hecha' ? di('comun.listoOtra') : di('comun.yaPuedesOtra')) : '');
  const quedo = (f: Fila) => (f.cosa.fase === 'hecha' ? di('comun.quedo', { resultado: resultado(f.cosa), n: f.tardo }) : f.cosa.fase === 'fallo' ? di('comun.fallo', { resultado: resultado(f.cosa), n: f.tardo }) : di('comun.quedo', { resultado: resultado(f.cosa), n: f.tardo }));
  // Al lector: principio, paso y final; no cada segundo.
  const dicho = (f: Fila) => `${nombrar(f.cosa)}: ${f.cosa.fase === 'en_curso' ? paso(f) || di('comun.estaCurso') : `${quedo(f)} ${otra(f)}`}`;
</script>

<div class="curso no-imprime" bind:clientHeight={alto}>
  {#each curso.mandando as m, k (k)}<div class="caja"><Icono n="reloj" t={18} /><span class="crece"><b>{m}</b><span class="tenue">{di('comun.mandando')}</span></span></div>{/each}
  {#each curso.filas as f (f.id)}
    <div class="caja {f.cosa.fase}" class:atiende={!['en_curso', 'hecha', 'fallo'].includes(f.cosa.fase)} data-fila={f.id}>
      {#if f.cosa.fase === 'en_curso'}
        <Icono n="reloj" t={18} /><span class="crece"><b>{nombrar(f.cosa)}</b><span class="tenue">{paso(f) ? `${paso(f)} · ${tiempo(f)}` : tiempo(f)}</span>{#if quien(f)}<span class="tenue">{quien(f)}</span>{/if}</span>
        {#if dura(f)}<i class="raya" aria-hidden="true"><b style:transform="scaleX({Math.min(0.97, f.lleva / dura(f))})"></b></i>{/if}
      {:else}
        <Icono n={f.cosa.fase === 'hecha' ? 'ok' : f.cosa.fase === 'fallo' ? 'caido' : 'aviso'} t={18} /><span class="crece"><b>{nombrar(f.cosa)}</b><span class="tenue">{quedo(f)}</span>{#if otra(f)}<span class="tenue">{otra(f)}</span>{/if}</span>
        {#if !pared}<button class="boton plano icono chico" aria-label={di('comun.quitarAviso')} onclick={() => curso.quitar(f.id)}><Icono n="cerrar" t={16} /></button>{/if}
      {/if}
    </div>
  {/each}
</div>
<div class="solo-lector" role="status" aria-live="polite" aria-atomic="false">{#each curso.mandando as m, k (k)}<p>{m}: {di('comun.mandando')}</p>{/each}{#each curso.filas as f (f.id)}<p>{dicho(f)}</p>{/each}</div>

<style>
  .curso { position: fixed; z-index: 45; left: 50%; bottom: calc(var(--alto-abajo) + 1rem); translate: -50% 0; display: grid; gap: 0.5rem; width: min(24rem, calc(100vw - 2rem)); pointer-events: none; }
  /* En iPad, a la izquierda: los botones de cada fila van a la derecha. */
  @media (min-width: 561px) and (max-width: 1080px) { .curso { left: 1rem; translate: none; width: min(24rem, calc(50vw - 2rem)); } }
  .caja { position: relative; display: flex; align-items: center; gap: 0.8rem; padding: 0.7rem 1rem 0.8rem; border: 1px solid var(--hondo); border-radius: var(--corte); background: var(--fondo-2); box-shadow: 0 20px 60px #000; overflow: hidden; animation: sube var(--medio) var(--peso); }
  .caja :global(> svg) { flex: none; color: var(--metal); } .crece { display: grid; min-width: 0; line-height: 1.35; overflow-wrap: anywhere; } .crece > b { font-weight: 500; } .tenue { font-size: 0.83rem; text-wrap: balance; font-variant-numeric: tabular-nums; }
  .hecha { border-color: var(--filo-fuerte); } .hecha :global(> svg) { color: var(--ok); } .atiende :global(> svg) { color: var(--aviso); } .fallo { border-color: #6b352d; } .fallo :global(> svg) { color: var(--caido); }
  .caja button { pointer-events: auto; flex: none; }
  .raya { position: absolute; inset: auto 0 0; height: 3px; background: var(--filo); } .raya b { display: block; height: 100%; background: var(--metal); transform-origin: left; transition: transform 900ms linear; }
  :global(:root[data-quieto]) .raya { display: none; }
</style>
