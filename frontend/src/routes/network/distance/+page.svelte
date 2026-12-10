<script lang="ts">
  import { tr, language } from '#lib/language/language.svelte';
  import { api, download, request } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import { useDevices } from '#lib/state/readings';
  import { ui } from '#lib/state/ui.svelte';
  import { num } from '#lib/format';
  import { FLOORS } from '#lib/home/iso';
  import Rings from '#lib/home/Rings.svelte';
  import Load from '#lib/components/Load.svelte';
  import Dialog from '#lib/components/Dialog.svelte';
  import Icon from '#lib/components/Icon.svelte';
  import Title from '#lib/components/Title.svelte';
  const r = use('map', () => request(api.GET('/network/wifi/map')), 'wifi'), eq = useDevices();
  let exports = $state(false), withDevices = $state(true);
  const q = $derived(`?${new URLSearchParams({ ...(withDevices ? {} : { devices: 'false' }), language: language.current })}`);
  const exits = (path: string, name: string) => { exports = false; void ui.attempt(() => download(`${path}${q}`, name)); };
  let floor = $state((FLOORS[0]?.id ?? ''));
  const SOURCE = { own: tr('network.calibratedFixedDevices'), home: tr('network.calibratedFixedDevicesAcross'), typical: tr('network.uncalibratedUsingTypicalValues') } as const;
  const name = (id: string | null, mac: string) => eq.data?.find((e) => e.id === id)?.name ?? mac.slice(-8);
</script>

<Title title={tr('network.distance')} note={tr('network.howFarEachDevice')}>
  {#snippet actions()}<button class="button" onclick={() => (exports = true)}><Icon n="download" t={18} /> {tr('network.exportFloorPlan')}</button>{/snippet}
</Title>
<div class="row floors" role="group" aria-label={tr('network.floor')}>{#each FLOORS as p (p.id)}<button class="button small" aria-pressed={floor === p.id} onclick={() => (floor = p.id)}>{p.title}</button>{/each}</div>
<Load {r} shape="map">
  {#snippet children(d)}
    {@const here = d.aps.filter((a) => a.location.floor === floor)}
    {@const rings = d.rings.filter((x) => here.some((a) => a.ap === x.ap))}
    <Rings {floor} aps={d.aps} rings={d.rings} devices={eq.data ?? []} />
    <div class="two">
      <section><h2>{tr('network.accessPointsFloor')}</h2>
        <ul>{#each here as a (a.ap)}<li><b>{a.ap}</b><span class="dim">{tr('network.dbmOneMeterN', { SOURCE: SOURCE[a.source], p0: num(a.p0), v3: num(a.n, 1) })}</span></li>{:else}<li class="dim">{tr('network.noAccessPointsFloor')}</li>{/each}</ul>
      </section>
      <section><h2>{tr('network.devices')}</h2>
        <ul>{#each [...rings].sort((a, b) => a.dCm - b.dCm) as x (x.mac)}<li><span class="grows">{name(x.device, x.mac)}</span><span class="dim">{x.ap}</span><span class="nums">{num(x.dCm / 100, 1)} m</span><span class="nums dim-very">{x.realCm != null ? tr('network.mReal', { m: num(x.realCm / 100, 1) }) : tr('network.am', { min: num(x.dMinCm / 100, 1), max: num(x.dMaxCm / 100, 1) })}</span></li>{:else}<li class="dim">{tr('network.nobodyConnectedFloorAccess')}</li>{/each}</ul>
      </section>
    </div>
  {/snippet}
</Load>

<Dialog bind:open={exports} title={tr('network.exportFloorPlan')}>
  <label class="checkbox"><input type="checkbox" bind:checked={withDevices} /> {tr('network.includeDevices')}</label>
  <p class="dim">{tr('network.exportedSvgScaleReady')}</p>
  <div class="row"><button class="button main" onclick={() => exits('/home/floorPlans', 'floorPlans.svg')}>{tr('network.wholeHouseOnePage')}</button>{#each FLOORS as p (p.id)}<button class="button" onclick={() => exits(`/home/floorPlans/${p.id}`, `plano-${p.id}.svg`)}>{p.title}</button>{/each}</div>
</Dialog>

<style>
  .floors { margin-bottom: 1.4rem; }
  .two { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 26rem), 1fr)); gap: 2rem clamp(2rem, 5vw, 5rem); margin-top: 2.4rem; } h2 { margin-bottom: 0.7rem; }
  li .grows { min-width: 7rem; } li { display: flex; flex-wrap: wrap; gap: 0.2rem 1.2rem; padding: 0.6rem 0; border-bottom: 1px solid var(--filo); font-size: 0.92rem; } .nums { min-width: 4.2rem; text-align: right; } li .dim-very { min-width: 8rem; }
</style>
