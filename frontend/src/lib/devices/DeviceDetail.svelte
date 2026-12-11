<script lang="ts">
  // What was read and what was typed by hand, on lines that don't mix. What isn't known is said so.
  import { tr } from '#lib/language/language.svelte';
  import { untrack } from 'svelte';
  import { api, request, type E } from '#lib/api/client';
  import { Pages } from '#lib/state/pages.svelte';
  import { use } from '#lib/state/resource.svelte';
  import { date, longDate, ago } from '#lib/format';
  import Icon from '#lib/components/Icon.svelte';
  import Footer from '#lib/components/Footer.svelte';
  import { day, saysWarranty, link, expires } from './detail';
  let { e, onEdit }: { e: E['Device']; onEdit?: () => void } = $props();
  const id = untrack(() => e.id), path = { device: id };
  const r = use(`versiones:${id}`, () => request(api.GET('/devices/{device}/versions', { params: { path } })), 'inventory');
  const p = new Pages<E['VersionChange']>((cursor) => request(api.GET('/devices/{device}/versions', { params: { path, query: { cursor } } })));
  type Field = 'os' | 'version' | 'serial' | 'model';
  const NAME: Record<Field, () => string> = { os: () => tr('common.system'), version: () => tr('common.version'), serial: () => tr('common.serialNumber'), model: () => tr('common.model') };
  const SOURCE: Record<E['VersionSource'], () => string> = { snmp: () => tr('devices.source_snmp'), restconf: () => tr('devices.source_restconf'), system: () => tr('devices.source_system'), ipp: () => tr('devices.source_ipp'), onvif: () => tr('devices.source_onvif'), agent: () => tr('devices.source_agent') };
  const source = (f: E['VersionSource']) => (Object.hasOwn(SOURCE, f) ? SOURCE[f]() : f);
  const l = $derived(e.softwareReading ?? null);
  const data = $derived(([['version', e.softwareVersion], ['os', e.softwareOs], ['serial', e.serial]] as const).map(([k, hand]) => ({ k, read: l?.[k] || null, hand: hand || null, via: r.data?.written[k] ?? null })).filter((x) => x.read || x.hand || x.k === 'version'));
  const docs = $derived(e.documents ?? []), empty = $derived(!l && !data.some((x) => x.hand) && !e.purchase && !e.warranty && !e.labels?.length && !docs.length);
</script>

<section>
  <div class="head"><h2>{tr('devices.record2')}</h2>{#if empty && onEdit}<button class="button small" onclick={onEdit}><Icon n="more" t={16} /> {tr('devices.addData')}</button>{/if}</div>
  <dl class="data">
    {#each data as x (x.k)}<div><dt>{NAME[x.k]()}</dt><dd>
      {#if x.read && l}<p><span class="mono">{x.read}</span> <small>{tr('devices.readDeviceVia', { ago: ago(l.last), source: source(l.source) })}</small></p>{/if}
      {#if x.hand}<p><span class="mono">{x.hand}</span> <small>{x.via ? tr('devices.written', { who: x.via.who, day: date(x.via.when) }) : tr('devices.writtenHand')}</small></p>{/if}
      {#if x.read && x.hand && x.read !== x.hand}<p class="warning-t"><Icon n="warning" t={14} /> {tr('devices.theyDontMatch')}</p>{/if}
      {#if x.k === 'version' && !x.read}<p class="dim"><Icon n="unknown" t={14} /> {tr('devices.notKnown')}{r.data?.unreadReason ? `: ${r.data.unreadReason}` : ''}</p>{/if}
    </dd></div>{/each}
    {#if l?.model}<div><dt>{tr('devices.modelReports')}</dt><dd><span class="mono">{l.model}</span></dd></div>{/if}
    {#if e.purchase}<div><dt>{tr('common.purchase')}</dt><dd>{day(e.purchase)}</dd></div>{/if}
    {#if e.warranty}{@const v = expires(e)}<div><dt>{tr('common.warranty')}</dt><dd><p class={v === 'soon' ? 'warning-t' : ''}>{#if v}<Icon n={v === 'soon' ? 'warning' : 'clock'} t={14} /> {/if}{day(e.warranty)}{#if v && e.warrantyDays != null}, {saysWarranty(e.warrantyDays)}{/if}</p></dd></div>{/if}
    {#if e.labels?.length}<div><dt>{tr('devices.tags')}</dt><dd class="row">{#each e.labels as t, ti (ti)}<a class="chip" href="/devices?{new URLSearchParams({ label: t })}">{t}</a>{/each}</dd></div>{/if}
    {#if docs.length}<div><dt>{tr('devices.linksNotes')}</dt><dd>{#each docs as d, i (i)}{@const u = d.type === 'link' ? link(d.value) : null}<p class="doc"><b>{d.title}</b> {#if u}<a href={u.href} target="_blank" rel="noopener noreferrer">{u.host}{u.pathname === '/' ? '' : u.pathname}<span class="viewer-only"> ({tr('devices.opensSeparately')})</span></a>{:else}<span>{d.value}</span>{/if}</p>{/each}</dd></div>{/if}
  </dl>
  {#if l || r.data?.data.length}<details class="collapsible" ontoggle={(ev) => { if (ev.currentTarget.open && !p.ready) void p.begin(); }}>
    <summary>{tr('devices.changesSeen')}</summary>
    <ul>{#each p.data as c (c.id)}<li><span><b>{Object.hasOwn(NAME, c.field) ? NAME[c.field]() : c.field}</b> <s class="mono">{c.before}</s> <Icon n="arrow" t={12} /> <span class="mono">{c.after}</span></span><span class="dim">{tr('devices.readingsBetween', { from: longDate(c.when), to: longDate(c.until) })}</span></li>{/each}</ul>
    <Footer {p} empty={tr('devices.noChangeHasSeen')} />
  </details>{/if}
</section>

<style>
  h2 { margin: 0; } .head { align-items: center; min-height: 2.4rem; margin-bottom: 0.6rem; } .data { margin: 0 0 0.6rem; } .data > div { display: grid; grid-template-columns: 9rem 1fr; gap: 1rem; padding: 0.65rem 0; border-bottom: 1px solid var(--edge); } dt { color: var(--t2); font-size: 0.88rem; } dd { margin: 0; overflow-wrap: anywhere; } dd p { margin: 0; } dd p :global(svg) { display: inline-block; vertical-align: -0.12em; } small { color: var(--t3); font-size: 0.82rem; }
  .doc { display: grid; padding: 0.2rem 0; } .doc b { font-weight: 500; } .doc span { white-space: pre-line; color: var(--t2); } .row { gap: 0.4rem; } .chip { text-decoration: none; white-space: normal; } .chip:hover { border-color: var(--metal); color: var(--t1); }
  li { display: flex; flex-wrap: wrap; justify-content: space-between; gap: 0.2rem 1rem; padding: 0.55rem 0; border-bottom: 1px solid var(--edge); font-size: 0.88rem; } li b { font-weight: 500; } s { color: var(--t3); }
  @media (max-width: 620px) { .data > div { grid-template-columns: 7rem 1fr; } }
</style>
