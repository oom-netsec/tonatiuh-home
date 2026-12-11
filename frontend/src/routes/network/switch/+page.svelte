<script lang="ts">
  import SortHeader from '#lib/components/SortHeader.svelte';
  import Sort from '#lib/components/Sort.svelte';
  import { Order } from '#lib/components/order.svelte';
  import { tr } from '#lib/language/language.svelte';
  import { page } from '$app/state';
  import { api, request, type E } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import { useDevices, useSwitch, useSwitches } from '#lib/state/readings';
  import { session } from '#lib/state/session.svelte';
  import { bps, duration, num, sum } from '#lib/format';
  import { live } from '#lib/state/live.svelte';
  import { value, poeValue } from '#lib/language/values';
  import { say } from '#lib/language/serverTexts';
  import { progress } from '#lib/state/progress.svelte';
  import { requestAction } from '#lib/network/actions';
  import Front from '#lib/network/Front.svelte';
  import PortDetail from '#lib/network/PortDetail.svelte';
  import Load from '#lib/components/Load.svelte';
  import Icon from '#lib/components/Icon.svelte';
  import NumberText from '#lib/components/Number.svelte';
  import Title from '#lib/components/Title.svelte';
  import ChooseSwitch from '#lib/network/ChooseSwitch.svelte';
  import { fromSw, chosen as swOf, key } from '#lib/network/switches';

  const switchKey = swOf(page.url), r = useSwitch(switchKey), eq = useDevices(), list = useSwitches(); // the layout rebuilds it if the switch changes
  const disp = use(key('actions', switchKey), () => request(api.GET('/actions', { params: { query: fromSw(switchKey) } })), 'switch');
  // Why this switch isn't written to: the «save» row says it or, if the core doesn't send it (read-only), the reason all ports share.
  const switchDevice = $derived(disp.data?.find((d) => d.port === null));
  const swReason = $derived(switchDevice ? switchDevice.whyNot : disp.data?.length && disp.data.every((d) => d.whyNot && d.whyNot === disp.data![0]!.whyNot) ? disp.data[0]!.whyNot : null);
  const noSaves = $derived(disp.data && !switchDevice?.actions.includes('save') ? (swReason ?? tr('network.switchDoesntAllowRight')) : undefined);
  const name = $derived(switchKey ? list.data?.find((s) => s.key === switchKey)?.name : undefined);
  let chosen = $state<string | null>(page.url.searchParams.get('port'));
  const withLive = (p: E['Port']): E['Port'] => { const t = live.traffic.get(key(p.port, switchKey)); return t ? { ...p, inBps: t.inBps, outBps: t.outBps } : p; };
  const ports = $derived((r.data?.ports ?? []).map(withLive));
  const sel = $derived(ports.find((p) => p.port === chosen) ?? null);
  const up = $derived(ports.filter((p) => p.state === 'up').length);
  const total = $derived(sum(ports.map((p) => p.inBps)));
  const order = new Order<E['Port']>('switch', { port: (p) => p.port, connected: (p) => p.description, link: (p) => (p.state === 'up' ? p.mbps : null), vlan: (p) => p.vlan, enters: (p) => p.inBps, exits: (p) => p.outBps, poe: (p) => p.poe?.watts ?? null, errors: (p) => p.errors, discards: (p) => p.discards }); // 1.20
</script>

<Title title={tr('network.switch')}>
  {#snippet actions()}
    {#if r.data && session.can('runAction')}<button class="button" class:main={r.data.unsaved} disabled={!!progress.reason || !!noSaves} title={progress.reason ?? noSaves} onclick={() => r.data && requestAction('save', null, r.data, undefined, switchKey)}><Icon n="save" t={18} /> {tr('network.saveSwitch')}</button>{/if}
  {/snippet}
</Title>
<ChooseSwitch />
{#if swReason}<p class="warning-t row"><Icon n="lock" t={18} /> {swReason}</p>{/if}

<Load {r} shape="figures">
  {#snippet children(sw)}
    {#if sw.error}<p class="warning-t row"><Icon n="warning" t={18} /> {tr('network.lastReadingFailed', { error: sw.error })}</p>{/if}
    {#if sw.unsaved}<p class="warning-t row"><Icon n="warning" t={18} /> {tr('network.unsavedChangesSwitchRestarts')}</p>{/if}
    {#if sw.name || sw.model || sw.description}<p class="dim">{[sw.name, sw.model, sw.description].filter(Boolean).join(' · ')}</p>{/if}
    {#if sw.unknowns?.length}<section class="unknowns" aria-labelledby="unknowns-h"><h2 id="unknowns-h" class="label">{tr('network.whatThisSwitchDoesntSay')}</h2><ul class="dim">{#each sw.unknowns as k (k)}<li>{say({ key: `switch.unknown.${k}`, data: {} }) ?? k}</li>{/each}</ul></section>{/if}
    <dl class="figures">
      <div><dt>{tr('network.throughputNow')}</dt><dd><NumberText v={total === null ? null : total / 1e6} d={0} u="Mb/s" metal /></dd></div>
      <div><dt>{tr('network.portsUp')}</dt><dd><NumberText v={up} u={tr('network.of2', { count: ports.length })} /></dd></div>
      <div><dt>{tr('network.temperature')}</dt><dd><NumberText v={sw.temperature} u="°C" /></dd></div>
      <div><dt>{tr('network.cpu')}</dt><dd><NumberText v={sw.cpu} u="%" /></dd></div>
      <div><dt>{tr('network.poeUsed')}</dt><dd><NumberText v={sw.poeUsedW} d={1} u={tr('network.w', { poeBudgetW: num(sw.poeBudgetW) })} /></dd></div>
      <div><dt>{tr('network.uptime')}</dt><dd class="txt">{sw.uptimeS == null ? tr('network.noData') : duration(sw.uptimeS / 60)}</dd></div>
      <div><dt>{tr('network.stpChanges')}</dt><dd><NumberText v={sw.stpChanges} /></dd></div>
    </dl>

    <Front {ports} board={switchKey ? (name ?? switchKey) : undefined} bind:chosen />

    {#if sel}
      <PortDetail p={sel} {sw} devices={eq.data ?? []} available={disp.error ? undefined : disp.data?.find((d) => d.port === sel.port)} noList={disp.error?.message} onClose={() => (chosen = null)} />
    {:else}
      <div class="box-table">
        <Sort or={order} /><table class="table tiles">
          <thead><tr><SortHeader or={order} k="port">{tr('network.port2')}</SortHeader><SortHeader or={order} k="connected">{tr('network.connected')}</SortHeader><SortHeader or={order} k="link">{tr('network.link')}</SortHeader><SortHeader or={order} k="vlan">{tr('network.vlan')}</SortHeader><SortHeader or={order} k="enters" class="right">{tr('network.enters')}</SortHeader><SortHeader or={order} k="exits" class="right">{tr('network.out')}</SortHeader><SortHeader or={order} k="poe" class="right">{tr('network.poe')}</SortHeader><SortHeader or={order} k="errors" class="right">{tr('network.errors')}</SortHeader><SortHeader or={order} k="discards" class="right">{tr('network.drops')}</SortHeader></tr></thead>
          <tbody>
            {#each order.sort(ports) as p (p.port)}
              <tr>
                <td class="main"><button class="link" onclick={() => (chosen = p.port)}>{p.port}</button></td>
                <td data-e={tr('network.connected')}>{p.description || tr('network.noDescription')}</td>
                <td data-e={tr('network.link')}>{#if p.state === 'up' && p.mbps != null}<span class:warning-t={p.slow}>{tr('network.mbS', { mbps: num(p.mbps), slow: p.slow ? tr('network.slow') : '' })}</span>{:else}<span class="dim-very">{p.state === 'up' || p.state == null ? tr('network.noData') : value(p.state)}</span>{/if}</td>
                <td data-e={tr('network.vlan')} class="nums">{p.trunk ? tr('network.trunk') : (p.vlan ?? '—')}</td>
                <td data-e={tr('network.enters')} class="right nums">{bps(p.inBps)}</td>
                <td data-e={tr('network.out')} class="right nums">{bps(p.outBps)}</td>
                <td data-e={tr('network.poe')} class="right nums">{p.poe ? (p.poe.watts ? `${num(p.poe.watts, 1)} W` : poeValue(p.poe.state)) : '—'}</td>
                <td data-e={tr('network.errors')} class="right nums" class:warning-t={!!p.errors}>{num(p.errors)}</td>
                <td data-e={tr('network.drops')} class="right nums" class:warning-t={!!p.discards}>{num(p.discards)}</td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {/if}
  {/snippet}
</Load>

<style>
  .unknowns { margin: 0 0 1.2rem; } .unknowns h2 { font-size: 0.9rem; margin: 0; } .unknowns ul { margin: 0.3rem 0 0; padding-left: 1.2rem; list-style: disc; }
  td.main .link { min-height: 24px; display: inline-flex; align-items: center; } /* 24 px target (WCAG 2.5.8) */
  .figures { display: flex; flex-wrap: wrap; gap: 1.4rem clamp(1.6rem, 3.4vw, 4rem); align-items: flex-end; margin: 0 0 2.4rem; }
  dt { font-size: 0.85rem; color: var(--t2); } dd { display: flex; margin: 0; font-size: 1.7rem; line-height: 1.2; } .txt { font-family: var(--headings); }
  .figures div:first-child dd { font-size: 3.4rem; font-weight: 300; line-height: 1.1; }
  .box-table { margin-top: 2.4rem; }
</style>
