<script lang="ts">
  import { tr, language } from '#lib/language/language.svelte';
  import type { E } from '#lib/api/client';
  import { session } from '#lib/state/session.svelte';
  import { bps, ago, ipUtil, num, byLanguage, rate } from '#lib/format';
  import Icon from '#lib/components/Icon.svelte';
  import NumberText from '#lib/components/Number.svelte';
  import PortMenus from './PortMenus.svelte';
  import PortHistory from './PortHistory.svelte';
  import { value, poeValue } from '#lib/language/values';
  import { progress } from '#lib/state/progress.svelte';
  import { TEXT } from './actions';
  let { p, sw, devices, available, noList, onClose }: { p: E['Port']; sw: E['Switch']; devices: E['Device'][]; available?: E['AvailableAction']; noList?: string; onClose: () => void } = $props();
  const joins = byLanguage((r) => new Intl.ListFormat(r, { type: 'disjunction' }));
  const list = (l: string[]) => joins().format(l.map((a) => (TEXT[a as keyof typeof TEXT]?.name ?? a).toLowerCase())).replace(/ [ou] /g, (y) => (language.current === 'es' ? ' ni ' : y)); // «no se puede A ni B»: Spanish only
</script>

<section class="detail arrives">
  <div class="head">
    <h2>{p.port}{p.description ? `, ${p.description}` : ''}</h2>
    <button class="button small" onclick={onClose}><Icon n="behind" t={16} /> {tr('network.allPorts')}</button>
  </div>
  <div class="two">
    <div>
      <dl class="live">
        <div><dt>{tr('network.enters')}</dt><dd><NumberText v={rate(p.inBps).v} d={rate(p.inBps).d} u={rate(p.inBps).u} metal /></dd></div>
        <div><dt>{tr('network.out')}</dt><dd><NumberText v={rate(p.outBps).v} d={rate(p.outBps).d} u={rate(p.outBps).u} metal /></dd></div>
      </dl>
      <dl class="data">
        <div><dt>{tr('network.status')}</dt><dd>{value(p.state) ?? tr('network.noData')}{p.changedAgoS != null ? tr('network.change', { ago: ago((sw.read ? Date.parse(sw.read) : Date.now()) - p.changedAgoS * 1000) }) : ''}</dd></div>
        <div><dt>{tr('network.link')}</dt><dd class:warning-t={p.slow}>{p.state === 'up' && p.mbps != null ? `${num(p.mbps)} Mb/s, ${value(p.duplex)}${p.slow ? tr('network.slowerShould') : ''}` : p.state === 'up' || p.state == null ? tr('network.noData') : '—'}</dd></div>
        <div><dt>{tr('network.vlan')}</dt><dd>{p.trunk ? tr('network.trunk') : (p.vlan ?? '—')}</dd></div>
        <div><dt>{tr('network.poe')}</dt><dd>{p.poe ? tr('network.poeClass', { state: poeValue(p.poe.state), watts: num(p.poe.watts, 1), class: p.poe.class }) : tr('network.none')}</dd></div>
        <div><dt>{tr('network.errorsDrops')}</dt><dd class:warning-t={!!(p.errors || p.discards)}>{p.errors == null ? tr('network.noData') : tr('network.discardsAndErrors', { errors: num(p.errors), discards: num(p.discards) })}</dd></div>
        {#if p.neighbor}<div><dt>{tr('network.neighborVia', { via: p.neighbor.via.toUpperCase() })}</dt><dd>{p.neighbor.name}, {p.neighbor.port}{p.neighbor.platform ? ` (${p.neighbor.platform})` : ''}</dd></div>{/if}
      </dl>
      <h3>{tr('network.addressesBehind')}</h3>
      <ul class="macs">
        {#each p.macs as m (m.mac)}<li><span class="grows">{#if m.device}<a href="/devices/{m.device}">{devices.find((e) => e.id === m.device)?.name ?? tr('network.device')}</a>{:else}{tr('network.unidentified')}{/if}</span><span class="mono">{ipUtil(m.ip) ?? ''}</span><span class="mono dim">{m.mac}</span></li>{:else}<li class="dim">{tr('network.noneRightNow')}</li>{/each}
      </ul>
    </div>
    <div>
      <h3>{tr('network.last24Hours')}</h3>
      {#key p.port}<PortHistory port={p.port} />{/key}
      {#if p.protected && !available?.whyNot}<p class="note"><Icon n="lock" t={16} /> {p.protected.blocks.length ? tr('network.protected') : tr('network.handleCare')}: {p.protected.warning}{#if p.protected.blocks.length} {tr('network.notAllowed', { blocks: list(p.protected.blocks) })}{/if}</p>{/if}
      {#if available?.whyNot}<p class="note"><Icon n="lock" t={16} /> {available.whyNot}</p>{/if}
      {#if session.can('runAction')}
        <div class="buttons">
          {#key p.port}<PortMenus {p} {sw} {available} {noList} />{/key}
        </div>
        {#if progress.reason}<p class="note"><Icon n="clock" t={16} /> {progress.reason}</p>{/if}
        <p class="note">{tr('network.everyChangeAsksPin')} {#if p.inBps != null && p.outBps != null}{tr('network.trafficTotal', { inBps: bps(p.inBps + p.outBps) })}{/if}</p>
      {/if}
    </div>
  </div>
</section>

<style>
  .detail { margin-top: 2.4rem; }
  .two { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1.35fr); gap: 2rem clamp(2rem, 4vw, 4.5rem); }
  .live { display: flex; gap: 3rem; margin: 0 0 1.4rem; } dt { color: var(--t2); font-size: 0.85rem; } dd { margin: 0; } .live dd { font-size: 2.7rem; font-weight: 300; line-height: 1.15; }
  .data { margin: 0 0 1.8rem; } .data div { display: flex; justify-content: space-between; gap: 1rem; padding: 0.6rem 0; border-bottom: 1px solid var(--edge); } .data dd { text-align: right; }
  h3 { margin-bottom: 0.7rem; }
  .macs li { display: flex; flex-wrap: wrap; gap: 0.2rem 1.2rem; padding: 0.55rem 0; border-bottom: 1px solid var(--edge); }
  .buttons { display: flex; flex-wrap: wrap; gap: 0.6rem; margin-top: 1.4rem; }
  .note { display: flex; align-items: center; gap: 0.5rem; margin: 1rem 0 0; font-size: 0.85rem; color: var(--t2); }
  @media (max-width: 900px) { .two { grid-template-columns: minmax(0, 1fr); } }
</style>
