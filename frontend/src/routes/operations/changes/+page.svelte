<script lang="ts">
  import SortHeader from '#lib/components/SortHeader.svelte';
  import Sort from '#lib/components/Sort.svelte';
  import { Order } from '#lib/components/order.svelte';
  import { tr } from '#lib/language/language.svelte';
  import { untrack } from 'svelte';
  import { page } from '$app/state';
  import { atAddress } from '#lib/state/address';
  import { api, request, type E } from '#lib/api/client';
  import { Pages } from '#lib/state/pages.svelte';
  import { moment } from '#lib/format';
  import Footer from '#lib/components/Footer.svelte';
  import ConfigTimeline from '#lib/operations/ConfigTimeline.svelte';
  import Title from '#lib/components/Title.svelte';
  const asks = page.url.searchParams, requestLevel = asks.get('severity') ?? '';
  let sender = $state(asks.get('sender') ?? ''), severity = $state(/^[0-7]$/.test(requestLevel) ? requestLevel : '');
  const filters = () => atAddress({ sender, severity });
  const log = new Pages<E['Syslog']>((cursor) => request(api.GET('/operations/syslog', { params: { query: { limit: 100, cursor, sender: sender || undefined, severity: severity === '' ? undefined : Number(severity) } } })));
  $effect(() => { void sender; void severity; void log.begin(); });
  const SEV = [tr('operations.emergency'), tr('operations.alert'), tr('operations.critical'), tr('operations.error'), tr('operations.warning'), tr('operations.notice'), tr('operations.informational'), tr('operations.debug')];
  let senders = $state<string[]>(untrack(() => (sender ? [sender] : [])));
  $effect(() => { const s = [...new Set([...senders, ...log.data.map((x) => x.sender)])]; if (s.length !== senders.length) senders = s.sort(); });
  const order = new Order<E['Syslog']>('syslog', { when: (x) => Date.parse(x.when), sender: (x) => x.sender, severity: (x) => x.severity, message: (x) => x.text }); // 1.20: sorts what's loaded
</script>

<Title title={tr('operations.changes')} note={tr('operations.whoTouchedDevicesConfiguration')} />
<section>
  <h2>{tr('operations.configuration')}</h2>
  <ConfigTimeline />
</section>
<section>
  <div class="head"><h2>{tr('operations.syslog')}</h2>
    <div class="row"><label><span class="viewer-only">{tr('operations.sender')}</span><select class="field" bind:value={sender} onchange={filters}><option value="">{tr('operations.allSenders')}</option>{#each senders as e (e)}<option>{e}</option>{/each}</select></label>
      <label><span class="viewer-only">{tr('operations.severity')}</span><select class="field" bind:value={severity} onchange={filters}><option value="">{tr('operations.anySeverity')}</option>{#each SEV as s, i (s)}<option value={String(i)}>{tr('operations.worst', { s })}</option>{/each}</select></label></div></div>
  <div class="box-table">{#if order.col}<p class="dim">{tr('common.sortsWhatLoadedNot')}</p>{/if}<Sort or={order} /><table class="table tiles">
    <thead><tr><SortHeader or={order} k="when">{tr('operations.when')}</SortHeader><SortHeader or={order} k="sender">{tr('operations.sender')}</SortHeader><SortHeader or={order} k="severity">{tr('operations.severity')}</SortHeader><SortHeader or={order} k="message">{tr('operations.message')}</SortHeader></tr></thead>
    <tbody>{#each order.sort(log.data) as x, i (x.when + i)}<tr><td class="main nums">{moment(x.when)}</td><td data-e={tr('operations.sender')}>{x.sender}</td><td data-e={tr('operations.severity')} class:down-t={x.severity <= 3} class:warning-t={x.severity === 4}>{SEV[x.severity] ?? x.severity}</td><td data-e={tr('operations.message')}><span>{#if x.code}<span class="mono gold code">{x.code}</span>{/if}<span class="mono">{x.text}</span></span></td></tr>{/each}</tbody>
  </table></div>
  <Footer p={log} empty={tr('operations.noMessagesMatchFilters')} />
</section>

<style>
  .code { margin-right: 0.7em; }
  section { margin-bottom: 3.4rem; } h2 { margin-bottom: 0.8rem; } .head h2 { margin: 0; } .head { align-items: center; } .head .field { min-width: 12rem; }
</style>
