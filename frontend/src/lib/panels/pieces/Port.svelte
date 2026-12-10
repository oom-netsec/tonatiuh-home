<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import { useSwitch } from '#lib/state/readings';
  import { value, poeValue } from '#lib/language/values';
  import { live } from '#lib/state/live.svelte';
  import { bps, num } from '#lib/format';
  import Load from '#lib/components/Load.svelte';
  import Icon from '#lib/components/Icon.svelte';
  let { port }: { port: string } = $props();
  const r = useSwitch(), t = $derived(live.traffic.get(port));
</script>

<Load {r} shape="lines" rows={2}>{#snippet children(s)}{@const p = s.ports.find((x) => x.port === port)}
  {#if s.error}<p class="warning-t"><Icon n="warning" t={16} /> {tr('panels.lastSwitchReadingFailed', { error: s.error })}</p>{/if}
  {#if p}<p><Icon n={p.state === 'up' ? 'ok' : p.state === 'off' ? 'close' : 'down'} t={16} /> <b>{p.port}</b> <span class="dim">{p.description}</span></p>
    <p>{value(p.state)}{p.state === 'up' ? `, ${num(p.mbps)} Mb/s` : ''}</p><p class="nums">{tr('panels.exitsEnters', { enters: bps(t?.inBps ?? p.inBps), exits: bps(t?.outBps ?? p.outBps) })}</p>{#if p.poe}<p class="dim">PoE: {poeValue(p.poe.state)}{p.poe.watts ? `, ${num(p.poe.watts, 1)} W` : ''}</p>{/if}
  {:else}<p class="note"><Icon n="unknown" t={16} /> {tr('panels.noLongerExists', { port })}</p>{/if}
{/snippet}</Load>

<style>p { margin: 0 0 0.25rem; display: flex; flex-wrap: wrap; align-items: center; gap: 0.2rem 0.5rem; font-size: 0.92rem; }</style>
