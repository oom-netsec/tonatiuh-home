<script lang="ts">
  import { tr, language } from '#lib/language/language.svelte';
  import { api, request } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import Load from '#lib/components/Load.svelte';
  import Title from '#lib/components/Title.svelte';
  const r = use('guides', () => request(api.GET('/devices/guides', { params: { query: { language: language.current } } })));
</script>

<Title title={tr('devices.guides')} note={tr('devices.whatDoWhenSomething')} />
<Load {r} shape="cards" empty={tr('devices.noGuidesYet')}>
  {#snippet children(l)}
    <div class="guides">{#each l as g, gi (gi)}<section><h2>{g.device}</h2><ol>{#each g.steps as p, pi (pi)}<li>{p}</li>{/each}</ol></section>{/each}</div>
  {/snippet}
</Load>

<style>
  .guides { display: grid; grid-template-columns: repeat(auto-fill, minmax(19rem, 1fr)); gap: 3rem clamp(2rem, 4vw, 5rem); }
  h2 { padding-bottom: 0.8rem; border-bottom: 1px solid var(--edge-strong); }
  ol { counter-reset: p; } li { counter-increment: p; display: grid; grid-template-columns: 2.6rem 1fr; padding: 0.9rem 0; border-bottom: 1px solid var(--edge); } li::before { content: counter(p); font: 300 1.5rem/1 var(--headings); color: var(--metal); }
</style>
