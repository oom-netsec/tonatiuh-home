<script lang="ts">
  import SortHeader from '#lib/components/SortHeader.svelte';
  import Sort from '#lib/components/Sort.svelte';
  import { Order } from '#lib/components/order.svelte';
  import { tr } from '#lib/language/language.svelte';
  import { api, request } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import { duration, date, num, byLanguage } from '#lib/format';
  import Load from '#lib/components/Load.svelte';
  import NumberText from '#lib/components/Number.svelte';
  import Title from '#lib/components/Title.svelte';
  const r = use('power', () => request(api.GET('/operations/power')));
  const EFFICIENCY = 0.8; // lo que se pierde al convertir batería a corriente alterna (estimado)
  // Lo escribe cada quien y se queda en su navegador, como en la app de hoy.
  const read = (k: string) => { try { const v = localStorage.getItem(`tonatiuh.power.${k}`); return v ? Number(v) : null; } catch { return null; } };
  let price = $state(read('price')), wh = $state(read('wh')), others = $state(read('others'));
  $effect(() => { for (const [k, v] of Object.entries({ price, wh, others })) try { localStorage.setItem(`tonatiuh.power.${k}`, v == null ? '' : String(v)); } catch { /* solo dura esta visita */ } });
  const currency = byLanguage((r) => new Intl.NumberFormat(r, { style: 'currency', currency: 'MXN' })); // en pesos, con el formato del idioma (MX$ en inglés)
  const weights = (k: number) => (price ? currency().format(k * price) : '—');
  const min = (w: number) => (wh && w + (others ?? 0) > 0 ? (wh * EFFICIENCY * 60) / (w + (others ?? 0)) : null);
  type P = { port: string; description: string; watts: number | null; kwhPerMonth: number | null };
  const order = new Order<P>('power', { port: (p) => p.port, device: (p) => p.description, usage: (p) => p.watts, watts: (p) => p.watts, month: (p) => p.kwhPerMonth }); // 1.20
</script>

<Title title={tr('operations.power')} note={tr('operations.whatSwitchDeliversOver')} />
<Load {r} shape="figures">
  {#snippet children(x)}{@const d = x.hours ? x : { ...x, watts: null, kwhPerMonth: null, ports: x.ports.map((p) => ({ ...p, watts: null, kwhPerMonth: null })) }}
    <dl class="figures"><div><dt>{tr('operations.averagePoe')}</dt><dd><NumberText v={d.watts} d={1} u="W" metal /></dd></div><div><dt>{tr('operations.perMonth')}</dt><dd><NumberText v={d.kwhPerMonth} d={1} u="kWh" /></dd></div><div><dt>{tr('operations.monthlyCost')}</dt><dd class="txt">{d.kwhPerMonth == null ? '—' : weights(d.kwhPerMonth)}</dd></div><div><dt>{tr('operations.upsWouldLast')}</dt><dd class="txt">{d.watts == null || min(d.watts) == null ? '—' : duration(min(d.watts)!)}</dd></div></dl>
    <p class="dim">{d.hours ? tr('operations.averageOverMeasuredHours', { hours: num(d.hours) }) : tr('operations.nothingHasMeasuredMonth')}</p>
    {#each d.gaps ?? [] as h (h.since)}<p class="dim">{tr('operations.noData', { since: date(h.since), until: date(h.until) })}</p>{/each}
    <div class="fields">
      <label class="label">{tr('operations.pricePerKwh')} <input class="field" type="number" min="0" step="0.01" bind:value={price} /></label>
      <label class="label">{tr('operations.upsBatteryWh')} <input class="field" type="number" min="0" bind:value={wh} /><span>{tr('operations.voltageTimesAhLabel')}</span></label>
      <label class="label">{tr('operations.otherDevicesW')} <input class="field" type="number" min="0" bind:value={others} /><span>{tr('operations.switchItselfModem')}</span></label>
    </div>
    {@const max = Math.max(1, ...d.ports.map((p) => p.watts ?? 0))}
    <div class="box-table"><Sort or={order} /><table class="table tiles"><thead><tr><SortHeader or={order} k="port">{tr('operations.port')}</SortHeader><SortHeader or={order} k="device">{tr('operations.device')}</SortHeader><SortHeader or={order} k="usage" class="t-bar">{tr('operations.usage')}</SortHeader><SortHeader or={order} k="watts" class="right">{tr('operations.watts')}</SortHeader><SortHeader or={order} k="month" class="right">{tr('operations.perMonth')}</SortHeader><th class="right">{tr('operations.cost')}</th></tr></thead>
      <tbody>{#each order.sort(d.ports) as p (p.port)}<tr><td class="main">{p.port}</td><td data-e={tr('operations.device')}>{p.description}</td><td class="t-bar"><i class="line"><b data-grows="x" style:transform="scaleX({(p.watts ?? 0) / max})"></b></i></td><td data-e={tr('operations.watts')} class="right nums">{p.watts == null ? '—' : `${num(p.watts, 1)} W`}</td><td data-e={tr('operations.perMonth')} class="right nums">{p.kwhPerMonth == null ? '—' : tr('operations.kwh', { kwhPerMonth: num(p.kwhPerMonth, 1) })}</td><td data-e={tr('operations.cost')} class="right nums">{p.kwhPerMonth == null ? '—' : weights(p.kwhPerMonth)}</td></tr>{:else}<tr><td colspan="6" class="dim">{tr('operations.noPortDeliveringPoe')}</td></tr>{/each}</tbody></table></div>
  {/snippet}
</Load>

<style>
  .figures { display: flex; flex-wrap: wrap; align-items: flex-end; gap: 1.2rem clamp(1.6rem, 4vw, 4.5rem); margin: 0 0 1.2rem; } dt { font-size: 0.85rem; color: var(--t2); } dd { display: flex; margin: 0; font-size: 1.8rem; line-height: 1.2; } .txt { font-family: var(--titulos); } .figures div:first-child dd { font-size: 3.4rem; font-weight: 300; line-height: 1.1; }
  .fields { display: grid; grid-template-columns: repeat(auto-fit, minmax(13rem, 1fr)); gap: 1rem 1.6rem; max-width: 60rem; margin: 2rem 0 2.6rem; align-items: start; } .label span { color: var(--t3); }
  .t-bar { width: 34%; } .line { display: block; height: 3px; background: var(--filo); overflow: hidden; } .line b { display: block; height: 100%; background: var(--metal); transform-origin: left; } @media (max-width: 700px) { td.t-bar { display: block !important; width: 100%; } .line { width: 100%; } }
</style>
