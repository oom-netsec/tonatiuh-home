<script lang="ts">
  import SortHeader from '#lib/components/SortHeader.svelte';
  import Sort from '#lib/components/Sort.svelte';
  import { Order } from '#lib/components/order.svelte';
  import { tr } from '#lib/language/language.svelte';
  import { api, request, type E } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import { ago, num } from '#lib/format';
  import Load from '#lib/components/Load.svelte';
  import Title from '#lib/components/Title.svelte';
  const r = use('neighbors', () => request(api.GET('/network/wifi/neighbors')), 'wifi');
  const order = new Order<E['Neighbor']>('neighbors', { network: (v) => v.ssid, band: (v) => v.band, channel: (v) => v.channel, signal: (v) => v.rssi, hears: (v) => v.ap, mac: (v) => v.mac }); // 1.20
</script>

<Title title={tr('network.neighbors')} note={tr('network.networksAccessPointsCan')} />
<Load {r}>
  {#snippet children(d)}
    {@const max = Math.max(1, ...d.channels.map((c) => c.networks))}
    <section class="canales">
      <div class="head"><h2>{tr('network.networksPerChannel')}</h2><p>{tr('network.read', { read: ago(d.read) })}</p></div>
      <div class="bars">
        {#each d.channels as c (c.band + c.channel)}
          <div class="bar"><span class="pole"><i data-grows="y" style:transform="scaleY({c.networks / max})"></i><span class="number val" style:bottom="{(c.networks / max) * 100}%">{c.networks}</span></span><b class="number">{c.channel}</b><span class="dim">{c.band}</span><span class="dim-very">{tr('network.upDbm', { strongest: c.strongest })}</span></div>
        {:else}<p class="empty">{tr('network.nothingRange')}</p>{/each}
      </div>
    </section>
    <section>
      <div class="head"><h2>{tr('network.suggestedChannel')}</h2><p>{tr('network.readOnlyControllerIsnt')}</p></div>
      <ul class="sugg">
        {#each d.suggestions as s (s.ap + s.channel)}
          <li><h3>{s.ap}</h3><p>{#if s.suggested}{tr('network.is2', { channel: s.channel })} <b class="gold">{s.suggested}</b> {tr('network.quieter')}{:else}{tr('network.channelBestOneClose', { channel: s.channel })}{/if}</p>
            <p class="load">{#each Object.entries(s.load) as [c, n] (c)}<span class:east={Number(c) === s.channel}>{tr('network.channel', { c, v2: num(n) })}</span>{/each}</p></li>
        {/each}
      </ul>
    </section>
    <section>
      <div class="head"><h2>{tr('network.whatRange')}</h2><p>{tr('network.networks', { n: d.neighbors.length })}</p></div>
      <div class="box-table"><Sort or={order} /><table class="table tiles">
        <thead><tr><SortHeader or={order} k="network">{tr('network.network')}</SortHeader><SortHeader or={order} k="band">{tr('network.band')}</SortHeader><SortHeader or={order} k="channel" class="right">{tr('network.channel2')}</SortHeader><SortHeader or={order} k="signal" class="right">{tr('network.signal')}</SortHeader><SortHeader or={order} k="hears">{tr('network.heard')}</SortHeader><SortHeader or={order} k="mac">{tr('network.mac')}</SortHeader></tr></thead>
        <tbody>{#each order.sort([...d.neighbors].sort((a, b) => b.rssi - a.rssi)) as v (v.mac + v.ap)}<tr><td class="main">{v.ssid || tr('network.hidden')}{#if v.own}<span class="chip">{v.own}</span>{/if}</td><td data-e={tr('network.band')}>{v.band}</td><td data-e={tr('network.channel2')} class="right nums">{v.channel}</td><td data-e={tr('network.signal')} class="right nums">{tr('network.dbm', { rssi: v.rssi })}</td><td data-e={tr('network.heard')}>{v.ap}</td><td data-e={tr('network.mac')} class="mono dim">{v.mac}</td></tr>{/each}</tbody>
      </table></div>
    </section>
  {/snippet}
</Load>

<style>
  section { margin-bottom: 3.4rem; }
  .bars { display: flex; gap: clamp(1rem, 3vw, 3rem); align-items: flex-end; overflow-x: auto; padding: 0.5rem 0; }
  .bar { display: grid; justify-items: center; gap: 0.15rem; font-size: 0.8rem; white-space: nowrap; min-width: 4.6rem; } .bar b { font-weight: 400; font-size: 1.15rem; margin-top: 0.4rem; } .val { position: absolute; left: 50%; translate: -50% 0; padding-bottom: 0.3rem; font-size: 1rem; color: var(--t2); }
  .pole { position: relative; display: block; margin-top: 1.8rem; width: 1.5rem; height: 9rem; border-bottom: 1px solid var(--filo-fuerte); } .pole i { display: block; height: 100%; background: linear-gradient(180deg, var(--metal), var(--hondo)); transform-origin: bottom; }
  .sugg { display: grid; grid-template-columns: repeat(auto-fit, minmax(17rem, 1fr)); gap: 1rem 3rem; } .sugg li { padding: 1rem 0; border-top: 1px solid var(--filo-fuerte); } .sugg h3 { margin-bottom: 0.4rem; } .sugg p { margin: 0 0 0.4rem; }
  .load { display: flex; gap: 1.2rem; font-size: 0.85rem; color: var(--t3); } .east { color: var(--t1); }
  .table .chip { margin-left: 0.8rem; }
</style>
