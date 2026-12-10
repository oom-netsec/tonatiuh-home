<script lang="ts">
  // Un día de presencia: cuándo estuvo en casa y en qué piso.
  import { tr } from '#lib/language/language.svelte';
  import { untrack } from 'svelte';
  import { api, request } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import { FLOORS } from '#lib/home/iso';
  import { hour, moment } from '#lib/format';
  import Load from '#lib/components/Load.svelte';
  import DayLine from './DayLine.svelte';
  import Lost from './Lost.svelte';
  let { device }: { device: string } = $props();
  const r = untrack(() => { const e = device; return use(`presencia:${e}`, () => request(api.GET('/home/presence/{device}', { params: { path: { device: e }, query: { hours: 24 } } })), 'wifi'); });
  const all = use('presence', () => request(api.GET('/home/presence')), 'wifi');
  const me = $derived(all.data?.find((p) => p.device === device));
  const floor = (p: string | null) => FLOORS.find((x) => x.id === p)?.title ?? tr('devices.home');
</script>

<div class="head"><h2>{tr('devices.presence')}</h2><p>{tr('devices.lastDay')} <a href="/devices/presence">{tr('devices.all')}</a></p></div>
{#if me}<Lost view={me.view} />{/if}
<Load {r} empty={tr('devices.noPresenceData')}>
  {#snippet children(l)}
    <DayLine {l} />
    <ul>{#each [...l].reverse() as t, ti (ti)}<li><span class="nums">{moment(t.since)} a {hour(t.until)}</span><span class="grows right">{t.atHome ? floor(t.floor) : tr('devices.away')}</span></li>{/each}</ul>
  {/snippet}
</Load>

<style>
  .head h2 { margin: 0; } ul { margin-top: 0.6rem; }
  li { display: flex; gap: 1rem; padding: 0.5rem 0; border-bottom: 1px solid var(--filo); font-size: 0.9rem; }
</style>
