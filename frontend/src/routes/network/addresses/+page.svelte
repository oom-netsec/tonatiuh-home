<script lang="ts">
  import SortHeader from '#lib/components/SortHeader.svelte';
  import Sort from '#lib/components/Sort.svelte';
  import { Order } from '#lib/components/order.svelte';
  import { tr } from '#lib/language/language.svelte';
  import { api, request, type E } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import { useDiagram } from '#lib/state/readings';
  import { searchable, ago } from '#lib/format';
  import { value } from '#lib/language/values';
  import Load from '#lib/components/Load.svelte';
  import Icon from '#lib/components/Icon.svelte';
  import Title from '#lib/components/Title.svelte';
  const r = use('addresses', () => request(api.GET('/network/addresses')), 'inventory');
  let q = $state(''), filter = $state<'all' | 'libresFija' | 'libresModem' | 'usadas' | 'differences'>('usadas');
  const FILTERS = [['usadas', tr('network.used')], ['all', tr('network.all')], ['libresFija', tr('network.freeStatic')], ['libresModem', tr('network.freeModemPool')], ['differences', tr('network.mismatched')]] as const;
  const passes = (d: E['Address']) => (filter === 'all' || (filter === 'libresFija' ? free(d) && !modem(d) : filter === 'libresModem' ? free(d) && modem(d) : filter === 'usadas' ? !free(d) : !!d.difference)) && (!chosen.length || chosen.includes(block(d))) && (!q || searchable(`${d.ip} ${d.name ?? ''} ${d.mac ?? ''} ${block(d)}`).includes(searchable(q)));
  // El bloque es el grupo en que está su tarjeta en el diagrama: los de la app anterior se importaron como grupos.
  const day = useDiagram();
  const blockOf = $derived.by(() => { const g = new Map((day.data?.groups ?? []).map((x) => [x.id, x.title])); return new Map((day.data?.nodes ?? []).flatMap((n) => (n.group && g.has(n.group) ? [[n.device, g.get(n.group)!] as const] : []))); });
  /** Con MAC no está libre aunque no tenga equipo */
  const free = (d: E['Address']) => d.mode === 'free' && !d.mac;
  /** Desde aquí reparte el módem: lo libre de antes sirve para una IP fija; lo de después, no. */
  const modem = (d: E['Address']) => num(d.ip) >= num(r.data?.dhcpStart ?? '');
  const freeOf = (d: E['Address']) => (modem(d) ? tr('network.freeModemSPool2') : tr('network.freeStaticUse2'));
  const NO = tr('network.noBlock');
  const block = (d: E['Address']) => (free(d) ? '' : d.device ? (blockOf.get(d.device) ?? NO) : tr('network.unidentified'));
  let chosen = $state<string[]>([]);
  const num = (ip: string) => ip.split('.').reduce((a, b) => a * 256 + Number(b), 0);
  // 1.21: como las demás tablas (se recuerda, «sin orden», «Ordenar por» en teléfono). Sin orden, por IP; «Vista» empieza por lo más nuevo.
  const order = new Order<E['Address']>('addresses', { ip: (d) => d.ip, name: (d) => d.name, block: (d) => block(d) || null, mode: (d) => d.mode, mac: (d) => d.mac, view: (d) => (d.view ? Date.parse(d.view) : null) }, ['view']);
  const byIp = (a: E['Address'], b: E['Address']) => num(a.ip) - num(b.ip);
  const end = (ip: string) => ip.split('.').pop();
</script>

<Title title={tr('network.addresses')} />
<Load {r} shape="table">
  {#snippet children(d)}
    {@const blocks = [...new Set(d.addresses.map(block).filter(Boolean))].sort((a, b) => a.localeCompare(b))}
    {@const zones = [{ title: tr('network.staticIps'), l: d.addresses.filter((x) => !modem(x)), modem: false }, { title: tr('network.handedOutModem'), l: d.addresses.filter(modem), modem: true }].map((z) => ({ ...z, free: z.l.filter(free).length }))}
    <p class="dim">{tr('network.network')} <span class="mono">{d.network}</span>. {tr('network.freeTotals', { fixed: tr('network.freeStaticUse', { n: zones[0]!.free }), modem: tr('network.freeModemSPool', { n: zones[1]!.free }) })}</p>
    {#each zones as z (z.modem)}{#if z.l.length}
      <section class="timezone" class:modem={z.modem}>
        <h2>{z.title} <span class="dim">{tr('network.range', { from: z.l[0]!.ip, to: `.${end(z.l.at(-1)!.ip)}` })} · {z.modem ? tr('network.freeModemSPool', { n: z.free }) : tr('network.freeStaticUse', { n: z.free })}</span></h2>
        <div class="map" aria-hidden="true">
          {#each z.l as x, i (x.ip)}<span class={free(x) ? 'free' : x.mode === 'free' ? 'dhcp' : x.mode} class:diff={x.difference} class:off={!!q && !passes(x)} style:grid-column-start={i ? undefined : ((Number(end(x.ip)) + 9) % 10) + 1} title="{x.ip} {x.name ?? (free(x) ? freeOf(x) : tr('network.unidentified2'))}">{end(x.ip)}</span>{/each}
        </div>
      </section>
    {/if}{/each}
    <p class="legend"><span><i class="fixed"></i>{tr('network.static')}</span><span><i class="reservation"></i>{tr('network.reserved')}</span><span><i class="dhcp"></i>{tr('network.dhcp')}</span><span><i class="free"></i>{tr('network.freeStatic')}</span><span><i class="m-free"></i>{tr('network.freeModemPool')}</span><span><i class="diff"></i>{tr('network.mismatched')}</span></p>
    <div class="row f-bar">
      <label class="grows finder"><span class="viewer-only">{tr('network.searchAddresses')}</span><Icon n="search" t={18} /><input class="field" bind:value={q} placeholder={tr('network.ipNameMac')} /></label>
      <div class="row" role="group" aria-label={tr('network.show')}>{#each FILTERS as [k, t] (k)}<button class="button small" aria-pressed={filter === k} onclick={() => (filter = k)}>{t}</button>{/each}</div>
    </div>
    <div class="row blocks" role="group" aria-label={tr('network.block')}>{#each blocks as b (b)}<button class="button small" aria-pressed={chosen.includes(b)} onclick={() => (chosen = chosen.includes(b) ? chosen.filter((x) => x !== b) : [...chosen, b])}>{b}</button>{/each}</div>
    <div class="box-table"><Sort or={order} /><table class="table tiles">
      <thead><tr><SortHeader or={order} k="ip">IP</SortHeader><SortHeader or={order} k="name">{tr('network.device')}</SortHeader><SortHeader or={order} k="block">{tr('network.block')}</SortHeader><SortHeader or={order} k="mode">{tr('network.mode')}</SortHeader><SortHeader or={order} k="mac">{tr('network.mac')}</SortHeader><SortHeader or={order} k="view" class="right">{tr('network.seen2')}</SortHeader></tr></thead>
      <tbody>
        {#each order.sort(d.addresses.filter(passes).sort(byIp)) as x (x.ip)}
          <tr><td class="main mono">{x.ip}</td><td data-e={tr('network.device')}>{#if x.device}<a href="/devices/{x.device}">{x.name}</a>{:else if free(x)}<span class="dim-very">{freeOf(x)}</span>{:else}<a class="warning-t" href="/network/record/{x.mac}">{tr('network.unidentified')}</a>{/if}{#if x.difference}<span class="warning-t t-diff"><Icon n="warning" t={14} /> {x.difference}</span>{/if}</td><td data-e={tr('network.block')}>{block(x) || '—'}</td><td data-e={tr('network.mode')}>{x.mode === 'free' ? '—' : x.mode === 'dhcp' ? 'DHCP' : value(x.mode)}</td><td data-e={tr('network.mac')} class="mono dim">{x.mac ?? '—'}</td><td data-e={tr('network.seen2')} class="right">{x.view ? ago(x.view) : '—'}</td></tr>
        {:else}<tr><td colspan="6" class="dim">{tr('network.noAddressMatches')}</td></tr>{/each}
      </tbody>
    </table></div>
  {/snippet}
</Load>

<style>
  .timezone { margin: 1.6rem 0; } .timezone h2 { margin-bottom: 0.8rem; } .timezone h2 span { font: 400 0.9rem var(--texto-f); margin-left: 0.6rem; } .modem { padding-top: 1.6rem; border-top: 1px solid var(--hondo); }
  /* de diez en diez: cada columna es la misma terminación y la vista no se pierde entre 254 */
  .map { display: grid; grid-template-columns: repeat(40, minmax(0, 1fr)); gap: 3px; }
  .map span { display: grid; place-items: center; aspect-ratio: 1.15; font: 400 0.74rem var(--titulos); color: var(--t2); border: 1px solid var(--filo-fuerte); min-width: 0; } .modem .free { color: var(--t3); border-style: dotted; border-color: var(--filo-fuerte); }
  .map .fixed { background: var(--metal); color: #14100a; border-color: var(--luz); } .map .reservation { background: #5b471b; color: var(--luz); border-color: var(--hondo); } .map .dhcp { background: #221d13; color: var(--t1); border-color: var(--brasa); } .map .diff { background: var(--aviso); color: #14100a; border-color: var(--aviso); }
  :global([data-theme='ivory']) .map .reservation:not(.diff) { background: #5e5c58; } :global([data-theme='ivory']) .map .dhcp:not(.diff) { background: #26262a; }
  .map span.off { background: none; border-color: var(--filo); color: var(--t3); }
  .legend { display: flex; flex-wrap: wrap; gap: 0.4rem 1.6rem; font-size: 0.82rem; color: var(--t2); } .legend span { display: inline-flex; align-items: center; gap: 0.5rem; } .legend i { width: 0.8rem; height: 0.8rem; border: 1px solid var(--filo-fuerte); } .legend .fixed { background: var(--metal); } .legend .reservation { background: #5b471b; } .legend .dhcp { background: #221d13; } .legend .diff { background: var(--aviso); }
  :global([data-theme='ivory']) .legend .reservation { background: #5e5c58; } :global([data-theme='ivory']) .legend .dhcp { background: #26262a; }
  .f-bar { margin: 2rem 0 1.4rem; } .finder { position: relative; min-width: 14rem; } .finder :global(svg) { position: absolute; left: 0.9rem; top: 0.85rem; color: var(--t3); } .finder .field { padding-left: 2.6rem; }
  .blocks { gap: 0.4rem; margin-bottom: 1.4rem; } .order { display: inline-flex; align-items: center; gap: 0.3rem; min-height: 2rem; padding: 0; border: 0; background: none; color: inherit; font: inherit; cursor: pointer; } .order:hover { color: var(--luz); }
  .t-diff { display: inline-flex; align-items: center; gap: 0.4rem; margin-left: 1rem; font-size: 0.84rem; }
  .legend .m-free { border-style: dotted; }
  @media (max-width: 1280px) { .map { grid-template-columns: repeat(20, minmax(0, 1fr)); } .map span { aspect-ratio: 1.5; font-size: 0.82rem; } } @media (max-width: 560px) { .map { grid-template-columns: repeat(10, minmax(0, 1fr)); } .map span { aspect-ratio: 1.2; } .timezone h2 span { display: block; margin: 0.2rem 0 0; } }
</style>
