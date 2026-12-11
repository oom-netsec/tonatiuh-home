<script lang="ts">
  // Distance map: used by Network and the time machine.
  import { tr } from '#lib/language/language.svelte';
  import type { E } from '#lib/api/client';
  import FloorPlan from './FloorPlan.svelte';
  import { toFloorPlan, roomsOf, inFloorPlan, names } from './floorPlan';
  let { floor, aps, rings, devices }: { floor: string; aps: { ap: string; location: E['Location'] }[]; rings: E['Ring'][]; devices: E['Device'][] } = $props();
  const here = $derived(aps.filter((a) => a.location.floor === floor).map((a) => ({ ...a, p: inFloorPlan(a.location) })));
  let width = $state(0);
  const small = $derived(width > 0 && width < 1000), k = $derived(small ? 1.35 : 1);
  const apColon = $derived([...here.map((a) => [a.p.x - 46 * k, a.p.y - 46 * k, a.p.x + 46 * k, a.p.y + 18]), ...rings.flatMap((x) => { const l = x.realCm != null && here.some((a) => a.ap === x.ap) ? devices.find((e) => e.id === x.device)?.location : null; if (!l || l.floor !== floor) return []; const q = inFloorPlan(l); return [[q.x - 13, q.y - 13, q.x + 13, q.y + 13]]; })]);
  // One bearing per device by the golden angle, skipping anything that would overlap another name.
  const set = $derived.by(() => {
    const boxes = [...names(roomsOf(floor), apColon, small).map((n) => n.box), ...apColon];
    return rings.flatMap((x, i) => {
      const a = here.find((y) => y.ap === x.ap);
      if (!a) return [];
      const e = devices.find((y) => y.id === x.device), name = e?.name ?? x.mac.slice(-8), w = name.length * 11.5 * k + 26, h = 16 * k;
      let best = { x: 0, y: 0, c: Infinity, left: false };
      for (let n = 0; n < 180; n++) {
        const left = n % 2 === 1, g = (i + (n >> 1)) * 2.39996, q = { x: a.p.x + x.dCm * Math.cos(g), y: a.p.y + x.dCm * Math.sin(g) };
        const box = left ? [q.x - w, q.y - h, q.x + 14, q.y + h] : [q.x - 14, q.y - h, q.x + w, q.y + h];
        const away = box[0]! < 4 || box[2]! > 1596 || box[1]! < 4 || box[3]! > 451 ? 3 : 0;
        const c = boxes.filter((p) => box[0]! < p[2]! && box[2]! > p[0]! && box[1]! < p[3]! && box[3]! > p[1]!).length + away;
        if (c < best.c) best = { ...q, c, left };
        if (!c) break;
      }
      best.x = Math.max(best.left ? w + 8 : 20, Math.min(best.left ? 1580 : 1584 - w, best.x)); // if the signal places it outside the house, it stays at the edge
      best.y = Math.max(24, Math.min(431, best.y));
      boxes.push(best.left ? [best.x - w, best.y - h, best.x + 14, best.y + h] : [best.x - 14, best.y - h, best.x + w, best.y + h]);
      return [{ ...x, a, name, px: best.x, py: best.y, left: best.left, real: e?.location?.floor === floor && x.realCm != null ? toFloorPlan(e.location.x, e.location.y) : null }];
    });
  });
</script>

<div class="box" class:small bind:clientWidth={width}>
<FloorPlan {floor} {small} busy={apColon} label={tr('home.estimatedDistanceDevicesTheir', { n: set.length })}>
  {#each set as x (x.mac)}<circle class="range" cx={x.a.p.x} cy={x.a.p.y} r={(x.dMinCm + x.dMaxCm) / 2} stroke-width={Math.max(8, x.dMaxCm - x.dMinCm)} /><circle class="ring" cx={x.a.p.x} cy={x.a.p.y} r={x.dCm} />{/each}
  {#each set as x (x.mac)}{#if x.real}<path class="real" d="M{x.real[0]} {x.real[1] - 11}l11 11-11 11-11-11z" />{/if}{/each}
  {#each set as x (x.mac)}<circle class="client" cx={x.px} cy={x.py} r="7" /><text class="rot" class:left={x.left} x={x.px + (x.left ? -14 : 14)} y={x.py + 7}>{x.name}</text>{/each}
  {#each here as a, ai (ai)}<circle class="ap" cx={a.p.x} cy={a.p.y} r="15" /><text class="rot ap-t" x={a.p.x} y={a.p.y - 24}>{a.ap}</text>{/each}
</FloorPlan>
</div>

<style>
  .box { overflow-x: auto; } @media (max-width: 700px) { .box :global(.sheet) { width: 54rem; } }
  .range { fill: none; stroke: var(--metal); opacity: 0.02; } .ring { fill: none; stroke: var(--metal); stroke-width: 1.6; opacity: 0.3; } .client { fill: var(--light); } .real { fill: none; stroke: var(--t2); stroke-width: 2.4; }
  .ap { fill: #0b0b0e; stroke: var(--metal); stroke-width: 4; } .rot { fill: var(--t1); font: 500 20px var(--text-font); paint-order: stroke; stroke: #0c0c0f; stroke-width: 5px; } .small .rot { font-size: 27px; } .left { text-anchor: end; } .ap-t { text-anchor: middle; fill: var(--light); font-family: var(--headings); }
</style>
