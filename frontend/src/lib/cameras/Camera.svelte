<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import type { E } from '#lib/api/client';
  import { live } from '#lib/state/live.svelte';
  import { home, FLOORS } from '#lib/home/iso';
  import { ago } from '#lib/format';
  import State from '#lib/components/State.svelte';
  import Icon from '#lib/components/Icon.svelte';
  import { untrack } from 'svelte';
  import type { Turns } from './turns.svelte';
  import { view, type State as Video } from './video';
  let { c, live: isLive, large = false, fills = false, onTouch, says, turns }: { c: E['Camera']; live: boolean; large?: boolean; /** fills its whole tile */ fills?: boolean; onTouch?: () => void; says?: string; /** cap on videos at once */ turns?: Turns } = $props();
  let v = $state<HTMLVideoElement>(), box = $state<HTMLElement>(), visible = $state(false), hidden = $state(document.hidden), e = $state<'still' | Video>('still'), message = $state(''), attempt = $state(0);
  const turn = Symbol('video');
  const status = $derived(live.states.get(c.device) ?? c.state);
  const wants = $derived(isLive && visible && !hidden), connect = $derived(wants && (!turns || turns.can(turn)));
  $effect(() => { if (!turns || !wants) return; const t = turns; untrack(() => t.request(turn)); return () => t.release(turn); });
  $effect(() => { if (!box) return; const or = new IntersectionObserver((x) => { visible = !!x[0]?.isIntersecting; }); or.observe(box); return () => or.disconnect(); });
  $effect(() => { const f = () => (hidden = document.hidden); document.addEventListener('visibilitychange', f); return () => document.removeEventListener('visibilitychange', f); });
  $effect(() => { void attempt; if (!connect || !v) return; const end = view(c.id, v, (x, m = '') => { e = x; message = m; }); return () => { end(); e = 'still'; }; });
  const floor = $derived(home.floors.find((p) => p.id === c.location?.floor));
</script>

<div class="camera" class:large class:fills bind:this={box}>
  <div class="frame">
    {#if floor && c.location}
      <svg viewBox="{c.location.y - 360} {c.location.x - 225} 800 450" preserveAspectRatio="xMidYMid slice" aria-hidden="true" class="floorPlan">
        <rect x="0" y="0" width={home.depth} height={home.width} />
        {#each floor.wallSegments as m, i (i)}<line class:ext={m.ext} x1={m.a[1]} y1={m.a[0]} x2={m.b[1]} y2={m.b[0]} />{/each}
        {#if c.location.angle != null}<path class="cone" transform="translate({c.location.y} {c.location.x}) rotate({90 - c.location.angle})" d="M0 0L230 -125A262 262 0 0 1 230 125Z" />{/if}<path class="here" d="M{c.location.y} {c.location.x - 18}l18 18-18 18-18-18z" />
      </svg>
    {/if}
    <video bind:this={v} class:yes={e === 'live'} muted autoplay playsinline aria-label={tr('cameras.video', { name: c.name })}></video>
    {#if turns?.wait(turn)}<p class="says" role="status"><Icon n="clock" t={20} /><span>{tr('cameras.waitingTurnVideosOnce', { n: turns.limit })}</span></p>{:else if e === 'connecting'}<p class="says"><span>{tr('cameras.requestingVideo')}</span></p>{:else if e === 'no_video' || e === 'cut'}<p class="says" role="status"><Icon n="warning" t={20} /><span>{e === 'cut' ? tr('cameras.videoDropped') : ''}{message || (e === 'cut' ? tr('cameras.requestingAgain') : tr('cameras.noVideoArrivedStill'))}</span><button class="button small" onclick={() => attempt++}>{tr('cameras.retry')}</button></p>{/if}
    {#if onTouch}<button class="touches" aria-label={says ?? tr('cameras.viewLarge', { name: c.name })} onclick={onTouch}></button>{/if}
  </div>
  <div class="footer"><b>{c.name}</b><span class="dim">{FLOORS.find((p) => p.id === c.location?.floor)?.title ?? ''}</span><span class="state"><State e={status} /></span>{#if status !== 'ok' && c.lastImage}<span class="dim">{tr('cameras.lastFrame', { lastImage: ago(c.lastImage) })}</span>{/if}</div>
</div>

<style>
  .camera { display: grid; align-content: start; gap: 0.7rem; min-width: 0; } .frame { position: relative; aspect-ratio: 16 / 9; border: 1px solid var(--edge-strong); background: radial-gradient(ellipse at 50% 40%, #131215, #060607 75%); overflow: hidden; }
  .frame:hover { border-color: var(--deep); }
  .floorPlan { position: absolute; inset: 0; width: 100%; height: 100%; } rect { fill: #0d0c0e; stroke: #2d2a26; stroke-width: 2; } line { stroke: #2d2a26; stroke-width: 3; } line.ext { stroke: var(--ember); stroke-width: 4; } .cone { fill: var(--metal); opacity: 0.16; } .here { fill: var(--light); }
  video { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; opacity: 0; transition: opacity 500ms var(--ease); } video.yes { opacity: 1; } .large video { object-fit: contain; background: #000; }
  .says { position: absolute; inset: auto 0 0; display: flex; align-items: center; gap: 0.6rem; margin: 0; padding: 0.5rem 0.9rem; min-height: 2.8rem; background: #08080a; font-size: 0.85rem; color: var(--t2); z-index: 1; pointer-events: none; } .says .button { pointer-events: auto; margin-left: auto; position: relative; z-index: 2; }
  .touches { position: absolute; inset: 0; border: 0; background: none; cursor: zoom-in; } .touches:focus-visible { outline-offset: -4px; }
  .footer { display: flex; flex-wrap: wrap; align-items: baseline; gap: 0.1rem 1rem; font-size: 0.85rem; } .footer b { font: 400 1.08rem var(--headings); } .state { margin-left: auto; }
  .fills { height: 100%; grid-template-rows: minmax(0, 1fr) auto; align-content: stretch; gap: 0.3rem; } .fills .frame { aspect-ratio: auto; min-height: 0; }
  .large { height: 100%; align-content: stretch; grid-template-rows: 1fr auto; } .large .frame { aspect-ratio: auto; border: 0; }
</style>
