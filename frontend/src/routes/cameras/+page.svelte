<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import { api, request } from '#lib/api/client';
  import { level } from '#lib/state/level.svelte';
  import { use } from '#lib/state/resource.svelte';
    import Camera from '#lib/cameras/Camera.svelte';
  import Load from '#lib/components/Load.svelte';
  import Icon from '#lib/components/Icon.svelte';
  import Title from '#lib/components/Title.svelte';
  const r = use('cameras', () => request(api.GET('/cameras')), 'inventory');
  // En Base, el mosaico espera: varios videos a la vez cansan a un aparato débil. Se enciende con un botón y se recuerda.
  const saved = (() => { try { return localStorage.getItem('tonatiuh.cameras'); } catch { return null; } })();
  let chosen = $state<boolean | null>(saved === null ? null : saved === '1');
  const all = $derived(chosen ?? level.current !== 'base');
  function changes() { chosen = !all; try { localStorage.setItem('tonatiuh.cameras', chosen ? '1' : '0'); } catch { /* solo esta visita */ } }
  // Audit: the big view follows the camera by id, so a list that changes under it doesn't switch cameras.
  let chosenId = $state<string | null>(null), d = $state<HTMLDialogElement>();
  const list = $derived(r.data ?? []), current = $derived(list.find((c) => c.id === chosenId) ?? null), i = $derived(current ? list.indexOf(current) : null);
  $effect(() => { if (!d) return; if (i !== null && !d.open) d.showModal(); if (i === null && d.open) d.close(); });
  const passes = (n: number) => { if (i !== null && list.length) chosenId = list[(i + n + list.length) % list.length]!.id; };
</script>

<Title title={tr('cameras.cameras')} note={r.data ? tr('cameras.camerasLive', { n: list.filter((c) => c.state === 'ok').length, total: list.length }) : undefined}>
  {#snippet actions()}<button class="button" aria-pressed={all} onclick={changes}><Icon n="cameras" t={18} /> {all ? tr('cameras.allLive') : tr('cameras.turnThemAll')}</button>{/snippet}
</Title>
<Load {r} shape="cards" empty={tr('cameras.noCamerasInventory')}>
  {#snippet children(l)}<div class="mosaic">{#each l as c (c.id)}<Camera {c} live={all && i === null} onTouch={() => (chosenId = c.id)} />{/each}</div>{/snippet}
</Load>

<dialog class="cinema" bind:this={d} aria-label={current?.name ?? tr('cameras.camera')} onclose={() => (chosenId = null)} onkeydown={(e) => { if (e.key === 'ArrowRight') passes(1); else if (e.key === 'ArrowLeft') passes(-1); }}>
  {#if current}
    {#key current.id}<Camera c={current} live large />{/key}
    <div class="controls">
      <button class="button icon" aria-label={tr('cameras.previousCamera')} onclick={() => passes(-1)}><Icon n="behind" /></button>
      <button class="button icon" aria-label={tr('cameras.nextCamera')} onclick={() => passes(1)}><Icon n="arrow" /></button>
      <button class="button icon" aria-label={tr('cameras.fullScreen')} onclick={() => (document.fullscreenElement ? document.exitFullscreen() : d?.requestFullscreen?.())}><Icon n="screen" /></button>
      <button class="button icon" aria-label={tr('cameras.close')} onclick={() => (chosenId = null)}><Icon n="close" /></button>
    </div>
  {/if}
</dialog>

<style>
  .mosaic { display: grid; grid-template-columns: repeat(auto-fill, minmax(min(100%, 24rem), 1fr)); gap: 2rem 1.4rem; }
  .cinema { width: 100vw; height: 100dvh; max-width: none; max-height: none; padding: 1rem 1.2rem; border: 0; background: #040405; corner-shape: round; border-radius: 0; } .cinema::backdrop { background: #040405; }
  .controls { position: absolute; top: calc(1rem + env(safe-area-inset-top)); right: 1.2rem; display: flex; gap: 0.5rem; z-index: 3; } .controls .button { background: #08080a; }
</style>
