<script lang="ts">
  // What happened on the network, with «See more». `object`: a device, a MAC or a port. Live arrivals are added; if the stream is lost, it is requested again.
  import { tr } from '#lib/language/language.svelte';
  import { untrack } from 'svelte';
  import { api, request, type E } from '#lib/api/client';
  import { Pages } from '#lib/state/pages.svelte';
  import { live } from '#lib/state/live.svelte';
  import { moment } from '#lib/format';
  import { linkOf, what } from './events';
  let { object, limit = 40, empty = tr('network.noRecentActivity') }: { object?: string; limit?: number; empty?: string } = $props();
  const or = untrack(() => object), n = untrack(() => limit);
  const p = new Pages<E['NetworkEvent']>((cursor) => request(api.GET('/network/events', { params: { query: { limit: n, cursor, object: or } } })));
  const key = (e: E['NetworkEvent']) => `${e.when} ${e.type} ${e.object}`;
  const own = (v: E['NetworkEvent']) => !or || v.object === or || v.device === or;
  let fresh = $state.raw(live.recent.filter(own));
  const arrives = (v: E['NetworkEvent']) => { if (!own(v)) return; fresh = [v, ...fresh]; if (fresh.length % 400 === 0) void p.begin().then(() => { if (!p.error) fresh = fresh.slice(0, 30); }); }; // open for days: old entries are left to the server
  $effect(() => { void live.lost; void untrack(p.begin); });
  $effect(() => { const not = [live.al('wifi', arrives), live.al('port', arrives)]; return () => not.forEach((f) => f()); });
  const events = $derived.by(() => { const already = new Set(p.data.map(key)); return p.ready ? [...fresh.filter((v) => !already.has(key(v))), ...p.data].sort((a, b) => new Date(b.when).getTime() - new Date(a.when).getTime()) : []; });
</script>

<ul class="moves">
  {#each events as e, i (key(e) + i)}{@const a = or ? null : linkOf(e)}<li><time class="nums" datetime={e.when}>{moment(e.when)}</time><span>{#if !or}{#if a}<a href={a}>{e.name ?? e.object}</a>{:else}{e.name ?? e.object}{/if}{/if}{`${or ? '' : ' '}${what(e)}`}</span></li>{/each}
</ul>
{#if p.error}<p class="warning-t" role="alert">{p.error}. <button class="link" onclick={p.ready ? p.more : p.begin}>{tr('network.retry')}</button></p>
{:else if !p.ready}<p class="empty">{tr('network.loading')}</p>
{:else if !events.length}<p class="empty">{empty}</p>
{:else if p.next}<button class="button small more" disabled={p.loading} onclick={p.more}>{p.loading ? tr('network.loading') : tr('network.showMore')}</button>{/if}

<style>
  .moves li { display: grid; grid-template-columns: 6.6rem 1fr; gap: 1rem; padding: 0.6rem 0; border-bottom: 1px solid var(--edge); font-size: 0.9rem; } time { color: var(--t3); } .more { margin-top: 1.2rem; }
</style>
