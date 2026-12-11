<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import { api, request } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import { FLOORS } from '#lib/home/iso';
  import { ago } from '#lib/format';
  import Load from '#lib/components/Load.svelte';
  import Icon from '#lib/components/Icon.svelte';
  import Title from '#lib/components/Title.svelte';
  import DayLine from '#lib/devices/DayLine.svelte';
  import Lost from '#lib/devices/Lost.svelte';
  // all together: who is here, on which floor, and their day on the same scale
  const r = use('presence-day', async () => {
    const l = await request(api.GET('/home/presence'));
    return Promise.all(l.map(async (p) => ({ ...p, day: await request(api.GET('/home/presence/{device}', { params: { path: { device: p.device }, query: { hours: 24 } } })).catch(() => null) })));
  }, 'wifi');
  const floor = (p: string | null) => FLOORS.find((x) => x.id === p)?.title;
</script>

<Title title={tr('devices.presence')} note={tr('devices.whoHomeTheirLast')} />
<Load {r} shape="table" empty={tr('devices.nobodyPresenceListTurn')}>
  {#snippet children(l)}
    <div class="todos">{#each l as p (p.device)}
      <article class:away={!p.atHome}>
        <div class="row between"><h2><Icon n={p.atHome ? 'home' : 'logout'} t={20} /> <a href="/devices/{p.device}">{p.name}</a></h2><b>{p.atHome ? (floor(p.floor) ?? tr('devices.home')) : tr('devices.away')}</b></div>
        <p class="dim">{p.atHome ? p.where : p.view ? tr('devices.seen3', { view: ago(p.view) }) : tr('devices.neverSeen')}</p>
        <Lost view={p.view} />
        {#if p.day}<DayLine l={p.day} />{:else}<p class="dim">{tr('devices.lastDayUnavailable')}</p>{/if}
      </article>
    {/each}</div>
    <p class="legend">{#each FLOORS as p, i (p.id)}<span><i class="p{i}"></i>{p.title}</span>{/each}</p>
  {/snippet}
</Load>

<style>
  article { padding: 1.6rem 0; border-bottom: 1px solid var(--edge); } h2 { display: flex; align-items: center; gap: 0.8rem; font-size: 1.35rem; font-weight: 400; } h2 a { text-decoration: none; } h2 a:hover { color: var(--light); } b { font: 400 1.35rem var(--headings); } .away b, .away h2 { color: var(--t2); } article > p { margin: 0.3rem 0 0.9rem; }
  .legend { display: flex; flex-wrap: wrap; gap: 0.4rem 1.6rem; margin-top: 1.2rem; font-size: 0.82rem; color: var(--t2); } .legend span { display: inline-flex; align-items: center; gap: 0.5rem; } .legend i { width: 0.8rem; height: 0.8rem; background: var(--deep); } .legend .p1 { background: var(--metal); } .legend .p2 { background: #8fa3b8; }
</style>
