<script lang="ts">
  // Routers and controllers (0.4): what each router or controller connector last read, as the catalog promises it. Read only.
  import { tr } from '#lib/language/language.svelte';
  import { api, request } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import { ago, bps, duration, num } from '#lib/format';
  import { value } from '#lib/language/values';
  import { say } from '#lib/language/serverTexts';
  import { CONNECTOR, clientCounts, known, unknownsOf } from '#lib/network/controllers';
  import { session } from '#lib/state/session.svelte';
  import Load from '#lib/components/Load.svelte';
  import Title from '#lib/components/Title.svelte';
  import Icon from '#lib/components/Icon.svelte';
  const r = use('controllers', () => request(api.GET('/network/controllers')), 'sources');
  // The admin also has each block: its URL says whether it reads over plain http, even before a first good read.
  const rB = session.can('setConnectorBlock') ? use('connector-blocks', () => request(api.GET('/connectors/blocks')), 'connectors') : null;
  const fieldsOf = (id: string) => rB?.data?.find((b) => b.id === id)?.fields;
  const nk = () => tr('network.noData');
  const state = (s: string | null) => known(s, (x) => value(x), nk());
  const rate = (v: number | null) => known(v, bps, nk());
  const speed = (v: number | null) => known(v, (x) => tr('network.mbS', { mbps: num(x), slow: '' }), nk());
</script>

<Title title={tr('network.controllers')} note={tr('network.controllersNote')} />
<Load {r} empty={tr('network.noControllers')}>
  {#snippet children(l)}
    {#each l as c (c.connector)}{@const d = c.data}
      <section class="reading" id="c-{c.connector}" aria-labelledby="h-{c.connector}">
        <div class="head">
          <h2 id="h-{c.connector}">{CONNECTOR[c.connector]}{#if d?.system.name}<span class="dim">&nbsp;· {d.system.name}</span>{/if}</h2>
          <p class="dim">{c.when ? tr('network.read', { read: ago(c.when) }) : tr('network.neverRead')}</p>
        </div>
        {#if c.error}<p class="warning-t row" role="status"><Icon n="warning" t={16} /> {d ? tr('network.lastGoodShown', { error: c.error }) : tr('network.couldntRead', { error: c.error })}</p>{/if}
        {#each unknownsOf(c, fieldsOf(c.connector)) as k (k)}<p class="warning-t row"><Icon n="lock" t={16} /> {say({ key: `network.unknown.${k}`, data: {} }) ?? k}</p>{/each}
        {#if d}
          {@const n = clientCounts(d.clients)}
          <div class="blocks">
            <div><h3>{tr('network.system')}</h3>
              <dl class="facts">
                <div><dt>{tr('network.name')}</dt><dd>{known(d.system.name, String, nk())}</dd></div>
                <div><dt>{tr('network.model')}</dt><dd>{known(d.system.model, String, nk())}</dd></div>
                <div><dt>{tr('network.version')}</dt><dd>{known(d.system.version, String, nk())}</dd></div>
                <div><dt>{tr('network.uptime')}</dt><dd>{known(d.system.uptimeS, (s) => duration(s / 60), nk())}</dd></div>
              </dl></div>
            {#if d.wan}<div><h3>{tr('network.wan')}</h3>
              <dl class="facts">
                <div><dt>{tr('network.link')}</dt><dd>{state(d.wan.state)}</dd></div>
                <div><dt>{tr('network.enters')}</dt><dd>{rate(d.wan.inBps)}</dd></div>
                <div><dt>{tr('network.out')}</dt><dd>{rate(d.wan.outBps)}</dd></div>
              </dl></div>{/if}
            <div><h3>{tr('network.clients')}</h3>
              <p>{tr('network.clientCounts', { all: n.all, wired: n.wired, wifi: n.wifi, unknown: n.unknown, lease: n.lease })}</p>
              {#if d.droppedNoMac}<p class="dim">{tr('network.droppedNoMac', { n: d.droppedNoMac })}</p>{/if}
              <p><a class="link" href="/devices/on-your-network">{tr('network.seeOnYourNetwork')}</a></p></div>
          </div>
          {#if d.interfaces.length}
            <h3 id="i-{c.connector}">{tr('network.interfaces')}</h3>
            <div class="box-table"><table class="table tiles" aria-labelledby="i-{c.connector}">
              <thead><tr><th scope="col">{tr('network.name')}</th><th scope="col">{tr('network.link')}</th><th scope="col">{tr('network.speed')}</th><th scope="col" class="right">{tr('network.enters')}</th><th scope="col" class="right">{tr('network.out')}</th><th scope="col" class="right">{tr('network.errors')}</th></tr></thead>
              <tbody>{#each d.interfaces as x (x.name)}<tr><td class="main mono">{x.name}</td><td data-e={tr('network.link')}>{state(x.state)}</td><td data-e={tr('network.speed')}>{speed(x.mbps)}</td><td class="right" data-e={tr('network.enters')}>{rate(x.inBps)}</td><td class="right" data-e={tr('network.out')}>{rate(x.outBps)}</td><td class="right" data-e={tr('network.errors')}>{known(x.errors, num, nk())}</td></tr>{/each}</tbody>
            </table></div>
          {/if}
          {#if d.aps.length}
            <h3 id="a-{c.connector}">{tr('network.aps')}</h3>
            <div class="box-table"><table class="table tiles" aria-labelledby="a-{c.connector}">
              <thead><tr><th scope="col">{tr('network.name')}</th><th scope="col">{tr('network.model')}</th><th scope="col" class="right">{tr('network.clients')}</th></tr></thead>
              <tbody>{#each d.aps as x (x.mac)}<tr><td class="main">{x.name ?? x.mac}</td><td data-e={tr('network.model')}>{known(x.model, String, nk())}</td><td class="right" data-e={tr('network.clients')}>{known(x.clients, num, nk())}</td></tr>{/each}</tbody>
            </table></div>
          {/if}
          {#each d.switches as s (s.mac)}
            <h3 id="s-{s.mac}">{s.name ?? s.mac}{#if s.model}<span class="dim">&nbsp;· {s.model}</span>{/if}</h3>
            {#if s.ports}
              <div class="box-table"><table class="table tiles" aria-labelledby="s-{s.mac}">
                <thead><tr><th scope="col">{tr('network.port2')}</th><th scope="col">{tr('network.link')}</th><th scope="col">{tr('network.speed')}</th><th scope="col">{tr('network.poe')}</th></tr></thead>
                <tbody>{#each s.ports as p (p.port)}<tr><td class="main mono">{p.port}</td><td data-e={tr('network.link')}>{state(p.state)}</td><td data-e={tr('network.speed')}>{speed(p.mbps)}</td><td data-e={tr('network.poe')}>{known(p.poe, (x) => (x ? tr('network.poeOn') : tr('network.poeOff')), nk())}</td></tr>{/each}</tbody>
              </table></div>
            {:else}<p class="dim">{tr('network.noPorts')}</p>{/if}
          {/each}
          {#if d.gateways?.length}
            <h3>{tr('network.gateways')}</h3>
            <ul class="plain">{#each d.gateways as g (g.mac)}<li>{g.name ?? g.mac} <span class="dim">· {known(g.model, String, nk())}</span></li>{/each}</ul>
          {/if}
        {/if}
      </section>
    {/each}
  {/snippet}
</Load>
<p class="dim more"><a class="link" href="/devices/connectors/add">{tr('network.addRouter')}</a></p>

<style>
  .reading { margin-bottom: 3.4rem; scroll-margin-top: 6rem; } .head { display: flex; flex-wrap: wrap; justify-content: space-between; align-items: baseline; gap: 0.4rem 1.4rem; margin-bottom: 0.8rem; }
  .reading h3 { font-size: 1.05rem; margin: 1.6rem 0 0.6rem; } .reading p { margin: 0 0 0.4rem; }
  .blocks { display: grid; grid-template-columns: repeat(auto-fit, minmax(15rem, 1fr)); gap: 0.4rem 2.4rem; }
  .facts { display: grid; gap: 0.3rem; margin: 0; } .facts div { display: flex; justify-content: space-between; gap: 1rem; border-bottom: 1px solid var(--edge); padding: 0.2rem 0; } .facts dt { color: var(--t3); } .facts dd { margin: 0; text-align: right; }
  .plain { list-style: none; padding: 0; margin: 0; } .more { margin-top: 1rem; }
</style>
