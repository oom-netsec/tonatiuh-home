<script lang="ts">
  // A device in the house: the same in Base, Plus and 3D.
  import type { E } from '#lib/api/client';
  import { STATE } from '#lib/format';
  import Icon from '#lib/components/Icon.svelte';
  let { e, s, near, chosen, side = null, tab, onTouch }: { e: E['Device']; s: E['Device']['state']; near: boolean; chosen: boolean; side?: [number, number] | null; tab: boolean; onTouch: () => void } = $props();
</script>

<button class="device {s}" class:near class:chosen class:caption={side || chosen} class:movido={side} tabindex={tab ? 0 : -1} aria-label="{e.name}, {STATE[s].toLowerCase()}" aria-pressed={chosen} onclick={onTouch}>
  <span class="piece">{#if near}<Icon n={e.icon} t={14} />{/if}</span>
  <span class="label" style:--dx={side && `${side[0].toFixed(1)}px`} style:--dy={side && `${side[1].toFixed(1)}px`} aria-hidden="true">{#if s === 'down' || s === 'warning'}<Icon n={s} t={14} />{/if}{e.name}</span>
</button>

<style>
  .device { position: absolute; left: 0; top: 0; translate: -50% -50%; width: max(24px, 1.5rem); height: max(24px, 1.5rem); padding: 0; border: 0; background: none; cursor: pointer; display: grid; place-items: center; color: var(--light); }
  .piece { display: grid; place-items: center; width: max(9px, 0.56rem); height: max(9px, 0.56rem); rotate: 45deg; background: var(--light); box-shadow: 0 0 0 2px #08080a, 0 0 0 3px var(--deep); }
  .device.unknown .piece { background: #08080a; box-shadow: 0 0 0 1.5px var(--t3); }
  .device.warning .piece { background: var(--warning); box-shadow: 0 0 0 2px #08080a, 0 0 0 3px var(--warning); }
  .device.down .piece { background: var(--down); box-shadow: 0 0 0 2px #08080a, 0 0 0 3px var(--down); }
  .device:hover .piece, .device.chosen .piece { background: #fff; box-shadow: 0 0 0 2px #08080a, 0 0 0 4px var(--light); }
  .device.near .piece { width: max(24px, 1.5rem); height: max(24px, 1.5rem); background: #0b0b0e !important; box-shadow: 0 0 0 1px var(--deep); color: var(--light); }
  .device.near.down .piece { box-shadow: 0 0 0 1.5px var(--down); color: var(--down); } .device.near.warning .piece { box-shadow: 0 0 0 1.5px var(--warning); color: var(--warning); }
  .device.near.chosen .piece { box-shadow: 0 0 0 2px var(--light); }
  .device.near .piece :global(svg) { rotate: -45deg; }
  .label { position: absolute; left: 50%; bottom: calc(100% + 1px); translate: -50% 0; display: none; align-items: center; gap: 0.35rem; padding: 0.12rem 0.5rem; background: #08080a; border: 1px solid var(--edge-strong); font-size: 0.75rem; white-space: nowrap; color: var(--t1); }
  .device.near .label { bottom: calc(100% + 10px); } .device.near .label { border-color: transparent; background: rgb(8 8 10 / 0.78); }
  .device:hover .label, .device:focus-visible .label, .device.caption .label { display: flex; }
  .device.movido .label { left: 50%; top: 50%; bottom: auto; translate: calc(-50% + var(--dx)) calc(-50% + var(--dy)); }
  .down .label { border-color: var(--down); color: #ffc9bf; } .warning .label { border-color: var(--warning); color: #ffd9b3; }
  .device:hover, .device:focus-visible { z-index: 3; }

  @container (max-width: 560px) { .label { font-size: 0.69rem; } }
</style>
