<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import { api, request } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import { live } from '#lib/state/live.svelte';
  import { duration } from '#lib/format';
  import Load from '#lib/components/Load.svelte';
  import NumberText from '#lib/components/Number.svelte';
  const r = use('bambu', () => request(api.GET('/devices/bambu')), 'bambu'), b = $derived(live.bambu ?? r.data);
</script>

<Load {r} shape="figures" rows={1}>{#snippet children()}{#if !b?.online}<p class="dim">{tr('panels.printerIsntAnswering')}</p>{:else if b.progress != null && b.remainingS}<p class="grows">{b.task}</p><p class="n"><NumberText v={b.progress} u="%" metal /></p><i class="line" aria-hidden="true"><b style:transform="scaleX({b.progress / 100})"></b></i><p class="dim">{tr('panels.missing', { time: duration(b.remainingS / 60) })}</p>{:else}<p class="dim">{tr('panels.notPrinting')}</p>{/if}{/snippet}</Load>

<style>p { margin: 0 0 0.3rem; } .grows { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; } .n { display: flex; font-size: 2rem; line-height: 1.1; } .line { display: block; height: 3px; background: var(--filo); } .line b { display: block; height: 100%; background: var(--metal); transform-origin: left; } .dim { font-size: 0.8rem; }</style>
