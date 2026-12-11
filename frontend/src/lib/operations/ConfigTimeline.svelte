<script lang="ts">
  // Configuration timeline: what changed, who, from where and which lines. What isn't known is said so.
  import { tr } from '#lib/language/language.svelte';
  import { untrack } from 'svelte';
  import { page } from '$app/state';
  import { api, request, type E } from '#lib/api/client';
  import { atAddress } from '#lib/state/address';
  import { Pages } from '#lib/state/pages.svelte';
  import { live } from '#lib/state/live.svelte';
  import { shortDate, dates, hour, moment, byLanguage } from '#lib/format';
  import Icon from '#lib/components/Icon.svelte';
  import Footer from '#lib/components/Footer.svelte';
  import DiffLine from './DiffLine.svelte';
  type C = E['TimelineChange'];
  const asks = page.url.searchParams, EQ = ['switch', 'ewc'] as const, TI = ['action', 'plan', 'session', 'lines', 'saved', 'inventory', 'effect', 'version'] as const;
  const one = <T extends string>(l: readonly T[], v: string | null): T | '' => l.find((x) => x === v) ?? '';
  const day = (v: string | null) => (v && /^\d{4}-\d{2}-\d{2}$/.test(v) && !Number.isNaN(Date.parse(v)) ? v : '');
  let device = $state(one(EQ, asks.get('device'))), type = $state(one(TI, asks.get('type'))), who = $state((asks.get('who') ?? '').slice(0, 64)), since = $state(day(asks.get('since'))), until = $state(day(asks.get('until'))), q = $state((asks.get('q') ?? '').slice(0, 64)), others = $state(asks.get('others') === 'yes');
  let whoList = $state.raw<string[]>([]) /* device and type are fixed lists: from the server only who is needed */, comparable = $state<string | null>(null), hasNew = $state(false), narrow = $state(false);
  // The day is local: from midnight of the first to midnight after the last.
  const start = (d: string) => new Date(`${d}T00:00:00`).toISOString(), final = (d: string) => new Date(new Date(`${d}T00:00:00`).getTime() + 864e5 - 1).toISOString();
  const p = new Pages<C>(async (cursor) => {
    const x = await request(api.GET('/operations/timeline', { params: { query: { limit: 100, cursor, device: device || undefined, who: who || undefined, type: type || undefined, since: since ? start(since) : undefined, until: until ? final(until) : undefined, q: q.trim() || undefined } } }));
    whoList = x.options.who;
    comparable = x.comparableSince;
    return x;
  });
  let writes: ReturnType<typeof setTimeout> | undefined;
  const begins = () => { hasNew = false; void p.begin(); };
  $effect(() => { untrack(begins); return () => clearTimeout(writes); });
  function filters(wait = 0) { clearTimeout(writes); writes = setTimeout(() => { atAddress({ device, who, type, since, until, q: q.trim(), others: others ? 'yes' : '' }); begins(); }, wait); }
  // New entries don't move what you're reading: they are offered.
  $effect(() => live.al('inventory', (d) => { if (d.object === 'line' || d.object === 'all') hasNew = true; }));
  const fromOthers = $derived(others || type === 'inventory' || type === 'effect' || type === 'version');
  const seen = $derived(p.data.filter((c) => c.lane === 'configuration' || fromOthers));
  const or = byLanguage((r) => new Intl.ListFormat(r, { type: 'disjunction' }));
  const DAY = dates({ weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' });
  const key = (c: string) => new Date(c).toDateString();
  const days = $derived(seen.reduce<{ k: string; l: C[] }[]>((r, c) => { const k = key(c.until ?? c.when), u = r.at(-1); if (u?.k === k) u.l.push(c); else r.push({ k, l: [c] }); return r; }, []));
  const DEVICE = { switch: () => tr('operations.switch2'), ewc: () => tr('operations.wiFiController2'), other: () => tr('operations.anotherDevice') }, TYPE: Record<C['type'], () => string> = { action: () => tr('operations.action'), plan: () => tr('operations.template'), session: () => tr('operations.session'), lines: () => tr('operations.lines'), saved: () => tr('operations.save'), inventory: () => tr('operations.inventory'), effect: () => tr('operations.effectPort'), version: () => tr('operations.version') };
  const ORIGIN: Record<C['origins'][number]['type'], () => string> = { action: () => tr('operations.tonatiuhAction'), plan: () => tr('operations.template2'), backup: () => tr('operations.backups2'), syslog: () => tr('operations.messageDevice'), revision: () => tr('operations.inventory2'), event: () => tr('operations.portEvent'), version: () => tr('operations.whatWasReadDevice') };
  const name = (m: object, k: string) => (Object.hasOwn(m, k) ? (m as Record<string, () => string>)[k]!() : k);
  const missing = (c: C, field: string) => c.unknown.find((x) => x.field === field);
  const hasMore = (c: C) => c.blocks.length || c.candidates.length || c.linked.length || c.unknown.length || c.origins.length || c.backupA || c.deviceId;
  // No proof, no author: it says who it could have been.
  const could = (c: C) => { const l = [...new Set(c.candidates.map((x) => x.who ?? tr('operations.someoneNoName')))]; return l.length > 2 ? tr('operations.one', { n: c.candidates.length }) : tr('operations.whoBeCould', { who: or().format(l) }); };
  const removes = () => { device = ''; type = ''; who = since = until = q = ''; filters(); };
  const hasFilters = $derived(!!(device || type || who || since || until || q.trim()));
</script>

<form class="filters" role="search" aria-label={tr('operations.filterChanges')} onsubmit={(e) => { e.preventDefault(); filters(); }}>
  <label class="label">{tr('operations.device')}<select class="field" bind:value={device} onchange={() => filters()}><option value="">{tr('operations.all')}</option>{#each EQ as x (x)}<option value={x}>{DEVICE[x]()}</option>{/each}</select></label>
  <label class="label">{tr('operations.who')}<select class="field" bind:value={who} onchange={() => filters()}><option value="">{tr('operations.anyone')}</option>{#each [...new Set([...(who ? [who] : []), ...(whoList)])] as x (x)}<option>{x}</option>{/each}</select></label>
  <label class="label">{tr('operations.what')}<select class="field" bind:value={type} onchange={() => filters()}><option value="">{tr('operations.everything')}</option>{#each TI as x (x)}<option value={x}>{TYPE[x]()}</option>{/each}</select></label>
  <label class="label">{tr('operations.day3')}<input class="field" type="date" bind:value={since} max={until || undefined} onchange={() => filters()} /></label>
  <label class="label">{tr('operations.day4')}<input class="field" type="date" bind:value={until} min={since || undefined} onchange={() => filters()} /></label>
  <label class="label grows">{tr('operations.text')}<input class="field" bind:value={q} maxlength="64" autocomplete="off" oninput={() => filters(350)} /></label>
  <label class="checkbox"><input type="checkbox" bind:checked={others} onchange={() => filters()} /> {tr('operations.alsoShowInventoryEffects')}</label>
  {#if hasFilters}<button type="button" class="button small floorPlan" onclick={removes}>{tr('operations.clearFilters')}</button>{/if}
</form>
<div role="status">{#if hasNew}<button class="button small" onclick={begins}><Icon n="clock" t={16} /> {tr('operations.newChangesShow')}</button>{/if}</div>

<div bind:clientWidth={null, (w: number) => { narrow = w < 760; }}>
  {#each days as d (d.k)}
    <h3>{DAY.format(new Date(d.l[0]!.until ?? d.l[0]!.when))}</h3>
    <ul>
      {#each d.l as c (c.id)}
        <li class:other={c.lane === 'others'}>
          <details class="collapsible">
            <summary>
              <time class="nums">{c.until ? tr('operations.between', { from: shortDate(c.when), to: shortDate(c.until) }) : hour(c.when)}</time>
              <span class="grows"><b>{c.what}</b>{#if c.unchanged}<small>{tr('operations.touchedLeftSamePut')}</small>{/if}{#if c.unchecked}<small class="warning-t">{tr('operations.perSyslogUnverified')}</small>{/if}</span>
              <span class="dim">{name(DEVICE, c.device)}</span>
              <span class="dim q">{c.who ?? (c.candidates.length ? could(c) : c.lane === 'others' ? '' : tr('operations.isntKnownWho'))}{c.since ? tr('operations.whereSince', { since: c.since }) : ''}</span>
            </summary>
            {#if hasMore(c)}<div class="more">
              {#if c.candidates.length}<p>{tr('operations.could')}</p><ul class="lock">{#each c.candidates as x, i (i)}<li>{x.who ?? tr('operations.someoneNoName')}{x.since ? tr('operations.whereSince', { since: x.since }) : ''}, {moment(x.when)}</li>{/each}</ul>{/if}
              {#each c.blocks as b, bi (bi)}<h4 class="mono">{b.block}</h4><div class="code">{#each b.rows as f, i (i)}<DiffLine {f} {narrow} />{/each}</div>{/each}
              {#if c.cuts}<p class="note">{tr('operations.moreLinesCompareTwo')}</p>{/if}
              {#if c.backupA && c.backupB}<a class="button small" href="/operations/backups?{new URLSearchParams({ device: c.device, a: c.backupA, b: c.backupB })}"><Icon n="compare" t={16} /> {tr('operations.compareFull')}</a>{/if}
              {#if c.deviceId}<a class="button small" href="/devices/{c.deviceId}">{tr('operations.openRecord2')}</a>{/if}
              {#each c.unknown as x, xi (xi)}<p class="note"><Icon n="unknown" t={16} /> {x.field === 'who' ? tr('operations.isntKnownWho') : x.field === 'since' ? tr('operations.isntKnownWhere') : x.field === 'blocks' ? tr('operations.isntKnownWhichLines') : tr('operations.isntKnownWhen')}: {x.reason}</p>{/each}
              {#if !c.blocks.length && !missing(c, 'blocks') && c.lane === 'configuration' && c.type !== 'saved' && !c.unchanged}<p class="note">{tr('operations.noConfigurationLines')}</p>{/if}
              {#each c.linked as x, i (i)}<p class="dim"><Icon n="arrow" t={14} /> {hour(x.when)} {x.text}</p>{/each}
              {#if c.origins.length}<p class="dim-very">{tr('operations.knows', { origins: [...new Set(c.origins.map((or) => name(ORIGIN, or.type)))].join(', ') })}</p>{/if}
            </div>{/if}
          </details>
        </li>
      {/each}
    </ul>
  {/each}
</div>
{#if p.ready && p.data.length && !seen.length}<p class="empty">{tr('operations.whatLoadedOnlyInventory')}</p>{/if}
<Footer {p} empty={hasFilters ? tr('operations.noChangesFilters') : tr('operations.nobodyHasTouchedConfiguration')} />
{#if comparable && p.ready && !p.next && p.data.length}<p class="dim-very">{tr('operations.beforeNothingCompare', { since: DAY.format(new Date(comparable)) })}</p>{/if}

<style>
  .filters { display: flex; flex-wrap: wrap; align-items: end; gap: 0.8rem 1rem; margin-bottom: 1.2rem; } .filters .label { min-width: 9rem; flex: 0 1 auto; } .filters .field { width: 100%; min-width: 0; } .filters .grows { flex: 1 1 14rem; }
  h3 { margin: 1.8rem 0 0.3rem; font-size: 0.95rem; color: var(--t2); font-weight: 450; } li { border-bottom: 1px solid var(--edge); } .other b { font-weight: 400; color: var(--t2); }
  summary b { font-weight: 500; } time { min-width: 6.5rem; color: var(--t3); } small { display: block; color: var(--t3); } .q { min-width: 12rem; }
  .more { display: grid; gap: 0.6rem; padding: 0.2rem 0 1.4rem; justify-items: start; } .more > * { margin: 0; } .code { width: 100%; padding: 0.4rem 0; border: 1px solid var(--edge-strong); background: #0a0a0c; font: 400 0.82rem/1.65 var(--mono); } .lock { display: grid; gap: 0.2rem; } .lock li { border: 0; color: var(--t2); } h4 { font-size: 0.85rem; font-weight: 500; color: var(--t2); }
  @media (max-width: 700px) { .filters .label { flex: 1 1 44%; min-width: 0; } .q { min-width: 0; flex-basis: 100%; padding-left: 1.45rem; } time { min-width: 0; } }
</style>
