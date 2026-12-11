<script lang="ts">
  // What is degrading, from what was measured. It never says something will fail.
  import { tr } from '#lib/language/language.svelte';
  import { api, request, type E } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import { date, shortDate, ago, num } from '#lib/format';
  import Load from '#lib/components/Load.svelte';
  import Icon from '#lib/components/Icon.svelte';
  import Title from '#lib/components/Title.svelte';
  import Metric from '#lib/operations/Metric.svelte';
  type T = E['Trend'];
  const r = use('trends', () => request(api.GET('/operations/trends')));
  const WHAT: Record<T['what'], () => string> = { errors: () => tr('operations.errors'), discards: () => tr('operations.discards'), speed: () => tr('operations.linkSpeed'), signal: () => tr('operations.wiFiSignal'), cable: () => tr('operations.cable') };
  const UNIT: Record<T['what'], () => string> = { errors: () => tr('operations.perDay'), discards: () => tr('operations.perDay'), speed: () => 'Mb/s', signal: () => 'dBm', cable: () => '' };
  const VIEW: Record<T['verdict'], { icon: string; class: string; title: () => string }> = { degrades: { icon: 'warning', class: 'warning-t', title: () => tr('operations.gettingWorse') }, improvement: { icon: 'ok', class: 't-ok', title: () => tr('operations.gettingBetter') }, stable: { icon: 'ok', class: 'dim', title: () => tr('operations.aboutSame') } };
  const ORDER: readonly T['verdict'][] = ['degrades', 'improvement', 'stable'];
  const who = (x: { name: string | null; port: string | null; mac: string | null }) => [x.name, x.port ?? x.mac].filter(Boolean).join(', ');
  const path = (x: { device: string | null; port: string | null; mac: string | null }) => (x.device ? `/devices/${x.device}` : x.port ? `/network/switch?${new URLSearchParams({ port: x.port })}` : x.mac ? `/network/record/${x.mac}` : null);
</script>

<Title title={tr('operations.trends')} note={tr('operations.whatWasMeasuredHow')} />
<Load {r} shape="lines">
  {#snippet children(d)}
    {#if !d.data.some((x) => x.verdict === 'degrades')}<p class="t-ok">{tr('operations.whatEnoughDataNothing')}</p>{/if}
    {#each ORDER as v (v)}{@const l = d.data.filter((x) => x.verdict === v)}{#if l.length}
      <section><h2>{VIEW[v].title()}</h2><ul>{#each l as x (x.id)}<li>
        <div class="head"><span class={VIEW[v].class}><Icon n={VIEW[v].icon} t={18} /></span><h3>{WHAT[x.what]?.() ?? x.what}</h3><span class="dim">{who(x)}</span></div>
        <p>{x.reason}</p>
        <dl><div><dt>{tr('operations.before', { from: shortDate(x.before.since), to: shortDate(x.before.until) })}</dt><dd>{x.before.value === null ? '—' : num(x.before.value, 1)} <small>{UNIT[x.what]?.() ?? x.unit}</small></dd><dd class="dim-very">{tr('operations.measurementsOverDays', { n: num(x.before.samples), days: x.before.days })}</dd></div><div><dt>{tr('operations.now2', { from: shortDate(x.now.since), to: shortDate(x.now.until) })}</dt><dd>{x.now.value === null ? '—' : num(x.now.value, 1)} <small>{UNIT[x.what]?.() ?? x.unit}</small></dd><dd class="dim-very">{tr('operations.measurementsOverDays', { n: num(x.now.samples), days: x.now.days })}</dd></div></dl>
        <p class="dim">{tr('operations.rule', { rule: x.rule })} {x.trust === 'high' ? tr('operations.highConfidence') : tr('operations.mediumConfidence')}{x.since ? ` ${tr('operations.seenSince', { since: date(x.since) })}` : ''}</p>
        {#if x.possible.length}<p class="note"><Icon n="unknown" t={16} /> {tr('operations.couldAlsoExplain', { can: x.possible.join('; ') })}</p>{/if}
        {#if x.changes.length}<details class="collapsible"><summary>{tr('operations.changesSeen', { n: x.changes.length })}</summary><ul class="cam">{#each x.changes as c (c.when)}<li><time class="nums dim">{date(c.when)}</time> {c.from ?? '—'} → {c.to ?? '—'}</li>{/each}</ul></details>{/if}
        {#if x.series}<details class="collapsible"><summary>{tr('operations.seeChart')}</summary><Metric key={x.series.key} hours={x.series.hours} name={WHAT[x.what]?.() ?? x.what} /></details>{/if}
        {#if x.review}<p>{x.review}.</p>{/if}
        {#if path(x)}<a class="button small" href={path(x)}>{x.device ? tr('operations.openRecord') : tr('operations.openPort')}<span class="viewer-only">: {who(x)}</span></a>{/if}
      </li>{/each}</ul></section>
    {/if}{/each}
    {#if d.noHistory.length}<section><h2>{tr('operations.notEnoughHistory')}</h2><p class="dim">{tr('operations.noOpinionYet')}</p><ul class="cam">{#each d.noHistory as x, i (i)}<li><Icon n="unknown" t={16} /> <b>{WHAT[x.what]?.() ?? x.what}</b> <span>{who(x)}</span> <span class="dim">{x.reason}</span></li>{/each}</ul></section>{/if}
    <p class="dim-very">{tr('operations.workedOut', { when: ago(d.computed) })}</p>
  {/snippet}
</Load>

<style>
  section { margin-bottom: 3.2rem; } h2 { margin-bottom: 0.6rem; } section > ul > li { padding: 1.1rem 0 1.3rem; border-bottom: 1px solid var(--edge); } .head { display: flex; flex-wrap: wrap; align-items: center; gap: 0.3rem 0.8rem; } .head h3 { margin: 0; font-size: 1.05rem; font-weight: 500; } p { margin: 0.4rem 0; max-width: 60rem; }
  dl { display: flex; flex-wrap: wrap; gap: 0.8rem 3rem; margin: 0.7rem 0; } dt { font-size: 0.83rem; color: var(--t2); } dd { margin: 0; font: 400 1.5rem/1.25 var(--headings); } dd.dim-very { font: 400 0.8rem var(--text-font); } small { font-size: 0.85rem; color: var(--t2); }
  .cam li { display: flex; flex-wrap: wrap; align-items: center; gap: 0.2rem 0.9rem; padding: 0.4rem 0; border-bottom: 1px solid var(--edge); } .cam b { font-weight: 500; } time { min-width: 10rem; }
</style>
