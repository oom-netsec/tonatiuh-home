<script lang="ts">
  import SortHeader from '#lib/components/SortHeader.svelte';
  import Sort from '#lib/components/Sort.svelte';
  import { Order } from '#lib/components/order.svelte';
  import { tr } from '#lib/language/language.svelte';
  import { api, request, type E } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import { duration, ago } from '#lib/format';
  import { SOURCE } from '#lib/operations/names';
  import Load from '#lib/components/Load.svelte';
  import State from '#lib/components/State.svelte';
  import Title from '#lib/components/Title.svelte';
  import { session } from '#lib/state/session.svelte';
  // 0.2: los aparatos configurados desde la interfaz, para cambiarlos (solo admin).
  const rB = session.can('setConnectorBlock') ? use('connector-blocks', () => request(api.GET('/connectors/blocks')), 'connectors') : null;
  const reload = (b: E['ConnectorBlock']) => (b.reload.state === 'up_to_date' ? tr('settings.upDate') : b.reload.state === 'pending' ? tr('settings.applyingChange') : tr('settings.couldntApply', { error: b.reload.error ?? '' }));
  const r = use('sources', () => request(api.GET('/settings/sources')), 'sources');
  const every = (s: number) => (s < 60 ? `${s} s` : duration(s / 60));
  const GRAVE = { down: 0, warning: 1, unknown: 2, ok: 3 } as Record<string, number>;
  const order = new Order<E['Source']>('sources', { source: (f) => SOURCE[f.id] ?? f.id, state: (f) => GRAVE[f.state] ?? null, every: (f) => f.intervalS, last: (f) => (f.lastGood ? Date.parse(f.lastGood) : null), detail: (f) => f.error }); // 1.20
</script>

<Title title={tr('settings.sources')} note={tr('settings.whereTonatiuhReadsEach')} />
<Load {r} shape="table" empty={tr('settings.noCollectorHasReported')}>{#snippet children(l)}
  <div class="box-table"><Sort or={order} /><table class="table tiles"><thead><tr><SortHeader or={order} k="source">{tr('settings.source')}</SortHeader><SortHeader or={order} k="state">{tr('settings.status')}</SortHeader><SortHeader or={order} k="every" class="right">{tr('settings.readsEvery')}</SortHeader><SortHeader or={order} k="last" class="right">{tr('settings.lastGoodRead')}</SortHeader><SortHeader or={order} k="detail">{tr('settings.detail')}</SortHeader></tr></thead>
    <tbody>{#each order.sort(l) as f (f.id)}<tr><td class="main">{SOURCE[f.id] ?? f.id}</td><td data-e={tr('settings.status')}><State e={f.state} /></td><td data-e={tr('settings.readsEvery')} class="right nums">{every(f.intervalS)}</td><td data-e={tr('settings.lastGoodRead')} class="right">{ago(f.lastGood)}</td><td data-e={tr('settings.detail')} class:warning-t={!!f.error}>{f.error ?? f.note ?? '—'}</td></tr>{/each}</tbody></table></div>
{/snippet}</Load>
{#if rB}
  <section class="devices">
    <div class="row head"><h2>{tr('settings.devicesConfigured')}</h2><a class="button" href="/devices/connectors/add">{tr('devices.addDevice2')}</a></div>
    <Load r={rB} empty={tr('settings.noneYetBuiltOnes')}>{#snippet children(l)}
      <ul>{#each l as b (b.id)}<li><b class="mono">{b.id}</b><span class:down-t={b.reload.state === 'failed'} class="dim">{reload(b)} · {ago(b.changed)}</span><a class="link" href="/devices/connectors/add?connector={b.id}" aria-label={tr('settings.configureN', { name: b.id })}>{tr('settings.configure')}</a></li>{/each}</ul>
    {/snippet}</Load>
  </section>
{/if}

<style>
  .devices { margin-top: 3rem; } .head { justify-content: space-between; align-items: center; margin-bottom: 1rem; }
  .devices li { display: flex; flex-wrap: wrap; gap: 0.4rem 1.4rem; align-items: baseline; padding: 0.8rem 0; border-bottom: 1px solid var(--filo); } .devices li .link { margin-left: auto; }
</style>
