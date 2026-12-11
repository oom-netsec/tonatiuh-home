<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import { untrack } from 'svelte';
  import { api, request, type E } from '#lib/api/client';
  import { ACTION } from '#lib/state/progress.svelte';
  import { use } from '#lib/state/resource.svelte';
  import { duration, date, dates, num } from '#lib/format';
  import Load from '#lib/components/Load.svelte';
  import Icon from '#lib/components/Icon.svelte';
  let { month }: { month: string } = $props();
  const r = untrack(() => { const m = month; return use(`reporte:${m}`, () => request(api.GET('/operations/reports/{month}', { params: { path: { month: m } } }))); });
  type R = E['Report'];
  type C = E['Coverage'];
  const fDay = dates({ day: 'numeric', month: 'short', timeZone: 'UTC' });
  const de = { provider: () => tr('operations.becauseProvider'), home: () => tr('operations.becauseHouse'), unknown: () => tr('operations.unknown') } as Record<string, () => string>;
  const CAUSE: Record<string, () => string> = { port: () => tr('operations.port2'), ap: () => tr('operations.accessPoint'), ap_away: () => tr('operations.accessPoint'), light: () => tr('operations.power2'), several: () => tr('operations.severalOnce'), fixed: () => tr('operations.fixedDevices'), internet: () => tr('operations.internet2'), switch: () => tr('operations.switch3'), change: () => tr('operations.changeOurs') };
  const says = (m: Record<string, () => string>, k: string) => (Object.hasOwn(m, k) ? m[k]!() : k);
  const NM = () => tr('operations.notMeasured'), min = (v: number | null) => (v === null ? NM() : duration(v)), n = (v: number | null) => (v === null ? NM() : num(v));
  const pct = (v: number | null) => (v === null ? NM() : `${num(v, 2)} %`), gb = (v: number | null) => (v === null ? NM() : `${num(v, 1)} GB`);
  const bars = (x: R) => [
    { title: tr('operations.minutesWithoutInternetPer2'), u: 'min', d: 0, l: x.days.map((d) => d.noInternet) },
    { title: tr('operations.downloadPerDay'), u: 'GB', d: 1, l: x.days.map((d) => d.downloadGb) },
  ];
</script>

{#snippet coverage(c: C)}{#if c.reason || c.pct < 100}<p class="note"><Icon n="info" t={16} /> {tr('operations.wasMeasured', { pct: num(c.pct) })}{c.reason ? `. ${c.reason}` : ''}</p>{/if}{/snippet}

<Load {r} shape="figures">
  {#snippet children(x)}
    {#if !x.complete}<p class="note"><Icon n="warning" t={16} /> {tr('operations.incompleteMonthDataUntil', { until: date(x.until) })}</p>{/if}
    <section><h2>{tr('operations.internet')}</h2>{@render coverage(x.internet.coverage)}
      <dl class="figures">
        <div class="largest"><dt>{tr('operations.availability')}</dt><dd>{pct(x.internet.availability)}</dd></div>
        <div><dt>{tr('operations.noInternet')}</dt><dd>{min(x.internet.noInternet)}</dd></div><div><dt>{tr('operations.becauseProvider')}</dt><dd>{min(x.internet.byProvider)}</dd></div><div><dt>{tr('operations.becauseHouse')}</dt><dd>{min(x.internet.atHome)}</dd></div>
        <div><dt>{tr('operations.latency')}</dt><dd>{x.internet.latencyMs === null ? NM() : `${num(x.internet.latencyMs)} ms`}</dd></div><div><dt>{tr('operations.download2')}</dt><dd>{x.internet.downloadMbps === null ? NM() : `${num(x.internet.downloadMbps)} Mb/s`}</dd></div><div><dt>{tr('operations.upload')}</dt><dd>{x.internet.uploadMbps === null ? NM() : `${num(x.internet.uploadMbps)} Mb/s`}</dd></div>
      </dl>
      {#each bars(x) as b (b.title)}{@const measured = b.l.filter((v) => v !== null)}{@const max = measured.length ? Math.max(...measured) : null}
        <figure><figcaption>{b.title}</figcaption><div class="bars value" role="img" aria-label={max === null ? tr('operations.notMeasuredAnyDay', { title: b.title }) : tr('operations.moreHeight2', { title: b.title, max: num(max, b.d), u: b.u })}>{#each b.l as v, i (i)}<span title="{fDay.format(new Date(`${x.days[i]!.date}T00:00:00Z`))}: {v === null ? tr('operations.notMeasured') : `${num(v, b.d)} ${b.u}`}" class:gap={v === null}><i style:height="{max ? ((v ?? 0) / max) * 100 : 0}%"></i></span>{/each}</div><table class="viewer-only"><caption>{b.title}</caption><tbody>{#each b.l as v, i (i)}<tr><th scope="row">{fDay.format(new Date(`${x.days[i]!.date}T00:00:00Z`))}</th><td>{v === null ? tr('operations.notMeasured') : `${num(v, b.d)} ${b.u}`}</td></tr>{/each}</tbody></table><p class="dim-very">{max === null ? tr('operations.stripedNotMeasured') : `${tr('operations.moreHeight', { max: `${num(max, b.d)} ${b.u}` })}${b.l.includes(null) ? ` · ${tr('operations.stripedNotMeasured')}` : ''}`}</p></figure>
      {/each}
    </section>
    <section><h2>{x.outages.total === null ? tr('operations.outagesNotMeasured') : tr('operations.outagesMonth', { n: x.outages.total })}</h2>{@render coverage(x.outages.coverage)}
      {#if x.outages.list.length}<div class="box-table"><table class="table tiles"><thead><tr><th>{tr('operations.when')}</th><th class="right">{tr('operations.lasted')}</th><th>{tr('operations.whose')}</th></tr></thead><tbody>{#each x.outages.list as c, ci (ci)}<tr><td class="main nums">{date(c.start)}</td><td class="right nums" data-e={tr('operations.lasted')}>{duration(c.minutes)}</td><td data-e={tr('operations.whose')}>{says(de, c.from)}</td></tr>{/each}</tbody></table></div>{#if x.outages.cuts}<p class="dim">{tr('operations.n50LongestShown')}</p>{/if}{:else if x.outages.total !== null}<p class="dim">{tr('operations.noMeasuredOutage')}</p>{/if}
    </section>
    <section><h2>{tr('operations.usage')}</h2>{@render coverage(x.usage.coverage)}
      <dl class="figures"><div><dt>{tr('operations.download2')}</dt><dd>{gb(x.usage.downloadGb)}</dd></div><div><dt>{tr('operations.upload')}</dt><dd>{gb(x.usage.uploadGb)}</dd></div><div><dt>{tr('operations.poeEnergy')}</dt><dd>{x.power.kwh === null ? NM() : `${num(x.power.kwh, 1)} kWh`}</dd></div></dl>{@render coverage(x.power.coverage)}
      <h3>{tr('operations.busiestPorts')}</h3>{@render coverage(x.usage.portCoverage)}
      {#if x.usage.ports.length}<div class="box-table"><table class="table tiles"><thead><tr><th>{tr('operations.port')}</th><th>{tr('operations.name')}</th><th class="right">{tr('operations.usage')}</th></tr></thead><tbody>{#each x.usage.ports as p (p.port)}<tr><td class="main">{p.port}</td><td data-e={tr('operations.name')}>{p.name ?? '—'}</td><td class="right nums" data-e={tr('operations.usage')}>{gb(p.gb)}</td></tr>{/each}</tbody></table></div>{/if}
    </section>
    <section><h2>{tr('operations.changes')}</h2>{@render coverage(x.changes.coverage)}
      <dl class="figures"><div><dt>{tr('operations.configuration2')}</dt><dd>{n(x.changes.configuration)}</dd></div><div><dt>{tr('operations.inventory3')}</dt><dd>{num(x.changes.inventory)}</dd></div><div><dt>{tr('operations.templates')}</dt><dd>{num(x.changes.plans)}</dd></div><div><dt>{tr('operations.scheduledDone')}</dt><dd>{num(x.changes.scheduledChanges.done)}</dd></div><div><dt>{tr('operations.scheduledNotDone')}</dt><dd>{num(x.changes.scheduledChanges.notDone + x.changes.scheduledChanges.failed)}</dd></div></dl>
      {#if x.changes.actions.length}<ul class="actions">{#each x.changes.actions as a (a.action)}<li>{ACTION[a.action] ?? a.action}: {tr('operations.fineFailed', { done: a.done, failed: a.failed })}</li>{/each}</ul>{/if}
      {#if x.changes.list.length}<div class="box-table"><table class="table tiles"><thead><tr><th>{tr('operations.when')}</th><th>{tr('operations.what')}</th><th>{tr('operations.who')}</th></tr></thead><tbody>{#each x.changes.list as c, i (c.when + i)}<tr><td class="main nums">{date(c.when)}</td><td data-e={tr('operations.what')}>{c.what}</td><td data-e={tr('operations.who')}>{c.who ?? tr('operations.unknown')}</td></tr>{/each}</tbody></table></div>{#if x.changes.cuts}<p class="dim">{tr('operations.n50NewestShown')}</p>{/if}{/if}
    </section>
    <section><h2>{tr('operations.health')}</h2>{@render coverage(x.health.coverage)}
      {#if x.health.incidents?.length}<ul class="actions">{#each x.health.incidents as i (i.cause)}<li>{says(CAUSE, i.cause)}: {num(i.total)}</li>{/each}</ul>{:else}<p class="dim">{x.health.incidents ? tr('operations.noIncidents') : tr('operations.incidentsCouldNotRead')}</p>{/if}
      {#if x.health.devices.length}<div class="box-table"><table class="table tiles"><thead><tr><th>{tr('operations.device')}</th><th class="right">{tr('operations.times')}</th><th class="right">{tr('operations.down')}</th></tr></thead><tbody>{#each x.health.devices as e (e.device)}<tr><td class="main">{e.name}</td><td class="right nums" data-e={tr('operations.times')}>{num(e.outages)}</td><td class="right nums" data-e={tr('operations.down')}>{duration(e.minutes)}</td></tr>{/each}</tbody></table></div>{/if}
      {#if x.backups.length}<h3>{tr('operations.backups')}</h3><ul class="actions">{#each x.backups as b (b.device)}<li>{b.name}: {b.total === null ? tr('operations.monthNoLongerKept') : num(b.total)}{b.last ? `, ${tr('operations.last', { when: date(b.last) })}` : ''}</li>{/each}</ul>{/if}
    </section>
    <p class="dim-very">{tr('operations.footerReport', { timezone: x.timezone })}</p>
  {/snippet}
</Load>

<style>
  section { margin-bottom: 3rem; } h2 { margin-bottom: 0.8rem; } h3 { margin: 1.6rem 0 0.5rem; } .figures { display: flex; flex-wrap: wrap; align-items: flex-end; gap: 1rem clamp(1.4rem, 3vw, 3.4rem); margin: 0 0 1.4rem; } dt { font-size: 0.85rem; color: var(--t2); } dd { margin: 0; font: 400 1.5rem/1.2 var(--headings); } .largest dd { font-size: 2.8rem; font-weight: 300; }
  figure { margin: 0 0 1.4rem; } figcaption { font-size: 0.88rem; color: var(--t2); margin-bottom: 0.4rem; } .bars { display: grid; grid-auto-flow: column; grid-auto-columns: 1fr; gap: 3px; height: 6rem; border-bottom: 1px solid var(--edge-strong); } .bars span { display: flex; align-items: flex-end; } .bars i { width: 100%; min-height: 1px; background: var(--metal); } .gap { background: repeating-linear-gradient(135deg, var(--edge) 0 3px, transparent 3px 7px); } figure p { margin: 0.3rem 0 0; }
  .actions { margin: 0 0 1.2rem; display: flex; flex-wrap: wrap; gap: 0.3rem 1.8rem; }
</style>
