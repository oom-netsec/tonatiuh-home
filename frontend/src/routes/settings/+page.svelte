<script lang="ts">
  import { tick } from 'svelte';
  import { tr, language, type Language } from '#lib/language/language.svelte';
  import type { E } from '#lib/api/client';
  import { level } from '#lib/state/level.svelte';
  import { session } from '#lib/state/session.svelte';
  import { ui } from '#lib/state/ui.svelte';
  import Icon from '#lib/components/Icon.svelte';
  import NumberText from '#lib/components/Number.svelte';
  import Title from '#lib/components/Title.svelte';
  const p = $derived(session.data!.preferences);
  const put = (c: Partial<E['Preferences']>) => ui.attempt(() => session.prefer(c));
  const LEVELS = [['auto', tr('settings.automatic'), tr('settings.startsBaseStepsUp')], ['base', tr('settings.base'), tr('settings.houseLayersNoGraphics')], ['plus', tr('settings.plus'), tr('settings.moreParticlesTransitions')], ['3d', '3D', tr('settings.houseRealTimeLight')]] as const;
  const SAID = { base: tr('settings.base'), plus: tr('settings.plus'), '3d': '3D' } as const;
  /** Shows at once; remembered in the account and, for the sign-in screen, on this device. */
  async function speak(i: Language) {
    const before = language.current;
    let outcome = false;
    await ui.attempt(async () => { outcome = await language.change(i); }); // even if it's the current one: cancels another one on its way
    if (!outcome || i === before) return;
    ui.notify(tr('settings.nowEnglish'));
    void tick().then(() => document.querySelector<HTMLElement>('.languages [aria-checked="true"]')?.focus());
    await ui.attempt(() => session.prefer({ language: i }));
  }
  let measuring = $state(false), fps = $state<number | null>(null), p1 = $state<number | null>(null);
  /** Two seconds of frames with something moving; outside here nothing is measured just because. */
  function measure() {
    measuring = true;
    const ms: number[] = [];
    let previous = 0;
    const t0 = performance.now();
    const step = (t: number) => {
      if (previous) ms.push(t - previous);
      previous = t;
      if (t - t0 < 2000) requestAnimationFrame(step);
      else { ms.sort((a, b) => b - a); fps = 1000 / (ms.reduce((a, b) => a + b, 0) / ms.length); p1 = 1000 / ms[Math.floor(ms.length / 100)]!; measuring = false; }
    };
    requestAnimationFrame(step);
  }
</script>

<Title title={tr('settings.appearance')} note={tr('settings.rememberedPerAccountAny')} />
<section>
  <h2>{tr('settings.theme')}</h2>
  <div class="themes" role="radiogroup" aria-label={tr('settings.theme')}>
    {#each [['gold', tr('settings.gold'), tr('settings.blackMetallicGold')], ['ivory', tr('settings.ivory'), tr('settings.blackIvorySameLight')]] as [k, t, n] (k)}
      <button role="radio" aria-checked={p.theme === k} data-theme={k} class="theme" onclick={() => put({ theme: k as 'gold' })}><img src="/brand/sol-{k}.svg" alt="" width="72" height="72" /><span class="fig">128</span><span class="t-edge"></span><span class="two"><b>{t}</b><small>{n}</small></span></button>
    {/each}
  </div>
</section>
<section>
  <h2>{tr('settings.language')}</h2>
  <div class="levels languages" role="radiogroup" aria-label={tr('settings.language')}>
    {#each [['es', tr('settings.espaOl')], ['en', tr('settings.english')]] as const as [k, t] (k)}<button role="radio" aria-checked={language.current === k} class="op" lang={k} onclick={() => speak(k)}><b>{t}</b></button>{/each}
  </div>
  <p class="dim">{tr('settings.deviceRoomNamesAnything')}</p>
</section>
<section>
  <h2>{tr('settings.effectsLevel')}</h2>
  <p class="dim">{tr('settings.now')} <b>{SAID[level.current]}</b>{p.level === 'auto' && level.ceiling !== '3d' ? tr('settings.deviceStayedBecauseNext', { level: SAID[level.ceiling] }) : ''}.</p>
  <div class="levels" role="radiogroup" aria-label={tr('settings.effectsLevel')}>
    {#each LEVELS as [k, t, n] (k)}<button role="radio" aria-checked={p.level === k} class="op" onclick={() => put({ level: k })}><b>{t}</b><span class="dim">{n}</span></button>{/each}
  </div>
  <div class="row">
    <button class="button" disabled={measuring} onclick={measure}>{measuring ? tr('settings.measuring') : tr('settings.measureDevice')}</button>
    {#if p.level === 'auto'}<button class="button" onclick={() => { level.forgetCeiling(); ui.notify(tr('settings.willStepUpAgain')); }}>{tr('settings.tryAgain')}</button>{/if}
    {#if fps !== null}<span class="measure"><NumberText v={fps} u={tr('settings.averageFps')} /> <NumberText v={p1} u={tr('settings.worst1')} /></span>{/if}
  </div>
</section>
<section>
  <h2>{tr('settings.motion')}</h2>
  <label class="checkbox"><input type="checkbox" checked={p.reduceMotion} onchange={(e) => put({ reduceMotion: e.currentTarget.checked })} /> {tr('settings.noMotionNothingAnimates')}</label>
  <p class="dim">{tr('settings.deviceAlreadyAsksSystem')}</p>
</section>
<section>
  <h2>{tr('settings.wallDisplay')}</h2>
  <p class="dim">{tr('settings.largeViewWithoutButtons')}</p>
  <a class="button" href="/wall"><Icon n="screen" t={18} /> {tr('settings.open')}</a>
</section>

<style>
  section { margin-bottom: 3.2rem; max-width: 72rem; } h2 { margin-bottom: 1rem; } section > p { margin-bottom: 1.2rem; }
  .themes { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 20rem), 1fr)); gap: 1rem; max-width: 52rem; }
  .theme { display: grid; grid-template-columns: auto 1fr; align-items: center; gap: 1rem 1.6rem; padding: 1.6rem; border: 1px solid #2b2824; border-radius: var(--cut); corner-shape: bevel; background: #08080a; text-align: left; cursor: pointer; } .theme[aria-checked='true'] { border-color: var(--metal); }
  .fig { font: 300 3.2rem/1 var(--headings); color: transparent; background: var(--metal-figure); background-clip: text; -webkit-background-clip: text; text-align: right; } .t-edge { grid-column: 1 / -1; height: 1px; background: var(--metal-edge); } .two { grid-column: 1 / -1; display: grid; } .two b { font: 400 1.2rem var(--headings); color: #f4efe4; } small { color: #b9b3a5; font-size: 0.85rem; }
  .levels { display: grid; grid-template-columns: repeat(auto-fit, minmax(14rem, 1fr)); gap: 0.9rem; margin-bottom: 1.3rem; } .op { display: grid; gap: 0.3rem; align-content: start; padding: 1.1rem 1.2rem; border: 1px solid var(--edge-strong); border-radius: var(--cut); corner-shape: bevel; background: var(--bg-1); text-align: left; cursor: pointer; font-size: 0.88rem; } .op b { font: 400 1.15rem var(--headings); } .op:hover { border-color: var(--deep); } .op[aria-checked='true'] { border-color: var(--metal); background: var(--veil); }
  .languages { max-width: 34rem; }
  .measure { display: inline-flex; gap: 1.6rem; font-size: 1.3rem; }
</style>
