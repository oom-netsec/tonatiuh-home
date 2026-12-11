<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import type { E } from '#lib/api/client';
  import { useDevices } from '#lib/state/readings';
  import { live } from '#lib/state/live.svelte';
  import { ago } from '#lib/format';
  import Load from '#lib/components/Load.svelte';
  import State from '#lib/components/State.svelte';
  import Icon from '#lib/components/Icon.svelte';
  let { devices, serve = false, links = true }: { devices?: string[]; serve?: boolean; links?: boolean } = $props();
  const r = useDevices();
  const de = (e: E['Device']) => live.states.get(e.id) ?? e.state, WEIGHT = { down: 0, warning: 1, unknown: 2, ok: 3 } as Record<string, number>;
  const order = (l: E['Device'][]) => [...l].sort((a, b) => (WEIGHT[de(a)] ?? 2) - (WEIGHT[de(b)] ?? 2));
  const list = (l: E['Device'][]) => (serve ? order(l.filter((e) => e.stage === 'in_use' && ['down', 'warning'].includes(de(e)))) : devices?.length ? [...new Set(devices)].map((id) => l.find((e) => e.id === id) ?? id) : order(l.filter((e) => e.stage === 'in_use')));
</script>

<Load {r} shape="lines" rows={3}>
  {#snippet children(l)}<ul>{#each list(l) as e (typeof e === 'string' ? e : e.id)}
    {#if typeof e === 'string'}<li class="dim"><Icon n="unknown" t={15} /> {tr('panels.deviceNoLongerExists')}</li>
    {:else}<li><State e={de(e)} text={false} />{#if links}<a class="grows" href="/devices/{e.id}">{e.name}</a>{:else}<span class="grows">{e.name}</span>{/if}{#if de(e) !== 'ok'}<span class="dim">{ago(live.sinceOf(e))}</span>{/if}</li>{/if}
  {:else}<li class="dim">{serve ? tr('panels.nothingNeedsAttention') : tr('panels.noDevices')}</li>{/each}</ul>{/snippet}
</Load>

<style>li { display: flex; align-items: center; gap: 0.6rem; min-height: 2rem; border-bottom: 1px solid var(--edge); font-size: 0.9rem; } a { text-decoration: none; } a:hover { color: var(--light); } .grows { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; } .dim { font-size: 0.8rem; white-space: nowrap; }</style>
