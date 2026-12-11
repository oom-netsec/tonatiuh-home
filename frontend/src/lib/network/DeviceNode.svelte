<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import { Handle, Position, type NodeProps } from '@xyflow/svelte';
  import type { E } from '#lib/api/client';
  import { addressText } from '#lib/format';
  import Icon from '#lib/components/Icon.svelte';
  import State from '#lib/components/State.svelte';
  let { data, selected, isConnectable }: NodeProps = $props();
  const d = $derived(data as { device: E['Device'] | null; state: E['Device']['state'] });
</script>

<div class="node {d.state}" class:sel={selected}>
  <Icon n={d.device?.icon ?? 'device'} t={24} />
  <span class="txt"><b title={d.device?.name}>{d.device?.name ?? tr('network.deletedDevice')}</b><span class="mono">{addressText(d.device?.interfaces ?? [])}</span></span>
  <State e={d.state} text={false} />
  {#each [Position.Top, Position.Right, Position.Bottom, Position.Left] as p (p)}<Handle type="source" position={p} id={p} {isConnectable} />{/each}
</div>

<style>
  .node { display: flex; align-items: center; gap: 0.75rem; width: 200px; height: 60px; padding: 0 0.9rem; border: 1px solid var(--edge-strong); border-radius: var(--cut); corner-shape: bevel; background: linear-gradient(180deg, #17161a, #0c0c0f); color: var(--metal); }
  .txt { flex: 1; min-width: 0; display: grid; line-height: 1.3; }
  b { display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; font-weight: 500; font-size: 13.5px; line-height: 1.18; color: var(--t1); } .mono { font-size: 11.5px; color: var(--t3); }
  .sel { border-color: var(--light); box-shadow: 0 0 0 1px var(--light); }
  .down { border-color: var(--down); } .warning { border-color: var(--warning); }
  .unknown { border-style: dashed; }
</style>
