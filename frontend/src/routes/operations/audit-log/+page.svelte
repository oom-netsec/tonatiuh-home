<script lang="ts">
  import SortHeader from '#lib/components/SortHeader.svelte';
  import Sort from '#lib/components/Sort.svelte';
  import { Order } from '#lib/components/order.svelte';
  import { tr } from '#lib/language/language.svelte';
  import { api, download, request, type E } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import { Pages } from '#lib/state/pages.svelte';
  import { session } from '#lib/state/session.svelte';
  import { ui } from '#lib/state/ui.svelte';
  import { auditEntry } from '#lib/language/serverTexts';
  import { auditEntryChanges } from '#lib/changes';
  import { searchable, ago, moment, num } from '#lib/format';
  import Load from '#lib/components/Load.svelte';
  import Icon from '#lib/components/Icon.svelte';
  import Footer from '#lib/components/Footer.svelte';
  import Title from '#lib/components/Title.svelte';
  const v = use('ok-audit-log', () => request(api.GET('/operations/auditLog/verification')));
  const p = new Pages<E['AuditEntry']>((cursor) => request(api.GET('/operations/auditLog', { params: { query: { limit: 100, cursor } } })));
  void p.begin();
  const detail = (t: string) => t.replace(/ \(revisión [0-9a-f-]{36}\)$/, ''); // su número no le dice nada a quien lee
  const object = (t: string) => (/^[0-9a-f]{8}-[0-9a-f-]{27}$/.test(t) ? `n.º ${t.slice(-6)}` : t);
  let q = $state('');
  const list = $derived(p.data.filter((a) => !q || searchable(`${a.who} ${auditEntry(a.what)} ${a.object ?? ''} ${a.detail} ${a.since}`).includes(searchable(q))));
  const order = new Order<E['AuditEntry']>('auditLog', { n: (a) => a.n, when: (a) => Date.parse(a.when), who: (a) => a.who, what: (a) => auditEntry(a.what) }); // 1.20: ordena lo cargado
</script>

<Title title={tr('operations.auditLog')} note={tr('operations.eachEntryCarriesPrevious')}>
  {#snippet actions()}{#if session.can('exportAuditLog')}<button class="button" onclick={() => ui.attempt(() => download('/operations/audit-log/export', 'auditLog.ndjson'))}><Icon n="download" t={18} /> {tr('operations.export')}</button>{/if}{/snippet}
</Title>
<Load r={v}>{#snippet children(x)}
  <div class="seal" class:badStreams={!x.intact}><Icon n={x.intact ? 'ok' : 'down'} t={30} /><div><h2>{x.intact ? tr('operations.intact') : tr('operations.brokenEntry', { firstFailure: x.firstFailure })}</h2><p class="dim">{tr('operations.entriesVerified', { lines: num(x.lines), verified: ago(x.verified) })}</p></div></div>
{/snippet}</Load>
<label class="finder"><span class="viewer-only">{tr('operations.searchLoadedEntries')}</span><Icon n="search" t={18} /><input class="field" bind:value={q} placeholder={tr('operations.searchWhatShown')} /></label>
<div class="box-table">{#if order.col}<p class="dim">{tr('common.sortsWhatLoadedNot')}</p>{/if}<Sort or={order} /><table class="table tiles">
  <thead><tr><SortHeader or={order} k="n" class="right">{tr('operations.entry')}</SortHeader><SortHeader or={order} k="when">{tr('operations.when')}</SortHeader><SortHeader or={order} k="who">{tr('operations.who')}</SortHeader><SortHeader or={order} k="what">{tr('operations.what')}</SortHeader><th>{tr('operations.beforeAfter')}</th><th>{tr('operations.result')}</th><th>{tr('operations.hash')}</th></tr></thead>
  <tbody>{#each order.sort(list) as a (a.n)}<tr>
    <td class="right nums dim-very" data-e={tr('operations.entry')}>{a.n}</td><td data-e={tr('operations.when')} class="nums">{moment(a.when)}</td><td data-e={tr('operations.who')}><span>{a.who}<small class="mono">{a.since}</small></span></td><td data-e={tr('operations.what')}><span>{auditEntry(a.what)}{#if a.object}<small title={a.object}>{object(a.object)}</small>{/if}</span></td>
    <td data-e={tr('operations.beforeAfter')}>{#each auditEntryChanges(a.before, a.after) as c (c.k)}<span class="ad">{#if c.k}<span class="dim-very">{c.k}</span>{/if}<s>{c.a}</s> <Icon n="arrow" t={12} /> {c.d}</span>{:else}—{/each}</td>
    <td data-e={tr('operations.result')}><span class="result" class:down-t={!a.ok}><Icon n={a.ok ? 'ok' : 'down'} t={15} /> {detail(a.detail) || (a.ok ? tr('operations.done') : tr('operations.notDone'))}</span></td><td data-e={tr('operations.hash')} class="mono dim-very" title={a.hash}>{a.hash.slice(0, 10)}</td></tr>{/each}</tbody>
</table></div>
<Footer {p} empty={tr('operations.auditLogEmpty')} />

<style>
  .seal { display: flex; align-items: center; gap: 1.2rem; margin-bottom: 2.2rem; color: var(--ok); } .seal h2 { color: var(--t1); font-size: 1.7rem; font-weight: 300; } .seal p { margin: 0.1rem 0 0; } .badStreams { color: var(--caido); }
  .finder { position: relative; display: block; max-width: 28rem; margin-bottom: 1.6rem; } .finder :global(svg) { position: absolute; left: 0.9rem; top: 0.85rem; color: var(--t3); } .finder .field { padding-left: 2.6rem; }
  small { display: block; color: var(--t3); font-size: 0.8rem; } .ad, .result { display: inline-flex; align-items: center; gap: 0.5rem; flex-wrap: wrap; } .ad s { color: var(--t3); }
</style>
