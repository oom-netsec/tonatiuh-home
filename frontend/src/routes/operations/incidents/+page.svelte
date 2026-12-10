<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import { api, request, type E } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import { duration, date, hour } from '#lib/format';
  import { value } from '#lib/language/values';
  import Load from '#lib/components/Load.svelte';
  import Icon from '#lib/components/Icon.svelte';
  import Title from '#lib/components/Title.svelte';
  const r = use('incidentes:30', () => request(api.GET('/operations/incidents', { params: { query: { days: 30 } } })), 'health');
  const ICON: Record<E['Incident']['cause'], string> = { port: 'switch', ap: 'ap', light: 'ray', several: 'devices', fixed: 'devices', internet: 'modem', switch: 'switch', change: 'pencil', ap_away: 'ap' };
  const min = (i: E['Incident']) => ((i.end ? new Date(i.end).getTime() : Date.now()) - new Date(i.start).getTime()) / 60000;
</script>

<Title title={tr('operations.incidents')} note={tr('operations.whatHappenedWhyTimeline')} />
<Load {r} shape="table" empty={tr('operations.noOutagesLast30')}>
  {#snippet children(l)}
    <p class="dim">{tr('operations.n30Days', { count: tr('operations.incidents2', { n: l.length }) })}</p>
    <ol>
      {#each l as i, k (i.id)}
        <li>
          <div class="when"><time datetime={i.start}>{date(i.start)}</time><b>{i.end ? duration(min(i)) : tr('operations.ongoing')}</b></div>
          <div class="point" class:still_there={!i.end}><Icon n={ICON[i.cause]} t={22} /></div>
          <details open={k === 0}>
            <summary><h2>{i.title}</h2><p class="dim">{i.why}</p></summary>
            <ul>{#each i.line as x (x.when + x.text)}<li><time class="nums">{hour(x.when)}</time><span>{x.text}</span><span class="dim-very">{value(x.source)}</span></li>{/each}</ul>
            <a class="button small" href="/operations/timeline?t={encodeURIComponent(new Date(new Date(i.start).getTime() + 6e4).toISOString())}"><Icon n="clock" t={16} /> {tr('operations.seeNetworkMoment')}</a>
          </details>
        </li>
      {/each}
    </ol>
  {/snippet}
</Load>

<style>
  ol > li { display: grid; grid-template-columns: 10rem 3.4rem minmax(0, 46rem); gap: 0 1.2rem; }
  .when { display: grid; align-content: start; justify-items: end; padding-top: 0.55rem; font-size: 0.85rem; color: var(--t2); } .when b { font: 400 1.25rem var(--titulos); color: var(--t1); }
  .point { position: relative; display: grid; justify-items: center; } .point :global(svg) { position: relative; z-index: 1; box-sizing: content-box; padding: 0.65rem; color: var(--metal); background: var(--fondo); border: 1px solid var(--filo-fuerte); } .still_there :global(svg) { color: var(--caido); border-color: var(--caido); } .point::after { content: ''; position: absolute; top: 0; bottom: 0; width: 1px; background: var(--filo-fuerte); }
  details { padding: 0.2rem 0 3rem; } summary { cursor: pointer; list-style: none; } summary::-webkit-details-marker { display: none; } summary h2 { font-size: 1.5rem; font-weight: 300; margin-bottom: 0.3rem; } summary:hover h2 { color: var(--luz); }
  details ul { margin: 1rem 0 1.3rem; } details ul li { display: grid; grid-template-columns: 4rem 1fr auto; gap: 1rem; padding: 0.55rem 0; border-top: 1px solid var(--filo); font-size: 0.92rem; } details time { color: var(--t3); }
  @media (max-width: 700px) { ol > li { grid-template-columns: 3rem minmax(0, 1fr); } .when { grid-column: 2; grid-row: 1; justify-items: start; display: flex; gap: 1rem; align-items: baseline; } .when b { font-size: 1rem; } .point { grid-row: 1 / 3; } details { grid-column: 2; } }
</style>
