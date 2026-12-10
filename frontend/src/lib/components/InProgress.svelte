<script lang="ts">
  // Lo que se le mandó a un equipo, en cualquier pantalla: mandando, en qué va, y cómo quedó.
  import { tr } from '#lib/language/language.svelte';
  import { progress, name, busy, stepOf, result, type Row } from '#lib/state/progress.svelte';
  import { session } from '#lib/state/session.svelte';
  import Icon from './Icon.svelte';
  let { wall = false }: { wall?: boolean } = $props();
  $effect(() => { progress.wall = wall; });
  // Los avisos flotantes se suben lo que mide: nunca se enciman.
  let height = $state(0);
  $effect(() => { document.documentElement.style.setProperty('--franja', `${height && height + 10}px`); });

  const lasts = (f: Row) => f.thing.durationS ?? 0;
  const step = (f: Row) => stepOf(f.thing);
  const time = (f: Row) => (!lasts(f) ? tr('common.goS', { carries: f.carries }) : f.carries <= lasts(f) ? tr('common.someSGo', { carries: f.carries, lasts: lasts(f) }) : tr('common.sFarTakingLonger', { carries: f.carries }));
  const who = (f: Row) => (!f.thing.who || (f.thing.who === session.data?.user && !('scheduledChange' in f.thing && f.thing.scheduledChange)) ? '' : (f.thing.who === 'automatic' || f.thing.who === 'automático') ? tr('common.automatic') : 'scheduledChange' in f.thing && f.thing.scheduledChange ? tr('common.scheduled2', { who: f.thing.who }) : tr('common.sent', { who: f.thing.who }));
  const other = (f: Row) => (!wall && busy(f.thing) && !progress.reason && session.can('runAction') ? (f.thing.phase === 'done' ? tr('common.doneCanSendAnother') : tr('common.canSendAnotherOne')) : '');
  const outcome = (f: Row) => (f.thing.phase === 'done' ? tr('common.outcome', { result: result(f.thing), n: f.timeout }) : f.thing.phase === 'failed' ? tr('common.failed', { result: result(f.thing), n: f.timeout }) : tr('common.outcome', { result: result(f.thing), n: f.timeout }));
  // Al lector: principio, paso y final; no cada segundo.
  const said = (f: Row) => `${name(f.thing)}: ${f.thing.phase === 'in_progress' ? step(f) || tr('common.progress') : `${outcome(f)} ${other(f)}`}`;
</script>

<div class="progress no-print" bind:clientHeight={height}>
  {#each progress.sending as m, k (k)}<div class="box"><Icon n="clock" t={18} /><span class="grows"><b>{m}</b><span class="dim">{tr('common.sending')}</span></span></div>{/each}
  {#each progress.rows as f (f.id)}
    <div class="box {f.thing.phase}" class:attends={!['in_progress', 'done', 'failed'].includes(f.thing.phase)} data-row={f.id}>
      {#if f.thing.phase === 'in_progress'}
        <Icon n="clock" t={18} /><span class="grows"><b>{name(f.thing)}</b><span class="dim">{step(f) ? `${step(f)} · ${time(f)}` : time(f)}</span>{#if who(f)}<span class="dim">{who(f)}</span>{/if}</span>
        {#if lasts(f)}<i class="line" aria-hidden="true"><b style:transform="scaleX({Math.min(0.97, f.carries / lasts(f))})"></b></i>{/if}
      {:else}
        <Icon n={f.thing.phase === 'done' ? 'ok' : f.thing.phase === 'failed' ? 'down' : 'warning'} t={18} /><span class="grows"><b>{name(f.thing)}</b><span class="dim">{outcome(f)}</span>{#if other(f)}<span class="dim">{other(f)}</span>{/if}</span>
        {#if !wall}<button class="button floorPlan icon small" aria-label={tr('common.dismissNotice')} onclick={() => progress.remove(f.id)}><Icon n="close" t={16} /></button>{/if}
      {/if}
    </div>
  {/each}
</div>
<div class="viewer-only" role="status" aria-live="polite" aria-atomic="false">{#each progress.sending as m, k (k)}<p>{m}: {tr('common.sending')}</p>{/each}{#each progress.rows as f (f.id)}<p>{said(f)}</p>{/each}</div>

<style>
  .progress { position: fixed; z-index: 45; left: 50%; bottom: calc(var(--alto-abajo) + 1rem); translate: -50% 0; display: grid; gap: 0.5rem; width: min(24rem, calc(100vw - 2rem)); pointer-events: none; }
  /* En iPad, a la izquierda: los botones de cada fila van a la derecha. */
  @media (min-width: 561px) and (max-width: 1080px) { .progress { left: 1rem; translate: none; width: min(24rem, calc(50vw - 2rem)); } }
  .box { position: relative; display: flex; align-items: center; gap: 0.8rem; padding: 0.7rem 1rem 0.8rem; border: 1px solid var(--hondo); border-radius: var(--corte); background: var(--fondo-2); box-shadow: 0 20px 60px #000; overflow: hidden; animation: sube var(--medio) var(--peso); }
  .box :global(> svg) { flex: none; color: var(--metal); } .grows { display: grid; min-width: 0; line-height: 1.35; overflow-wrap: anywhere; } .grows > b { font-weight: 500; } .dim { font-size: 0.83rem; text-wrap: balance; font-variant-numeric: tabular-nums; }
  .done { border-color: var(--filo-fuerte); } .done :global(> svg) { color: var(--ok); } .attends :global(> svg) { color: var(--aviso); } .failed { border-color: #6b352d; } .failed :global(> svg) { color: var(--caido); }
  .box button { pointer-events: auto; flex: none; }
  .line { position: absolute; inset: auto 0 0; height: 3px; background: var(--filo); } .line b { display: block; height: 100%; background: var(--metal); transform-origin: left; transition: transform 900ms linear; }
  :global(:root[data-still]) .line { display: none; }
</style>
