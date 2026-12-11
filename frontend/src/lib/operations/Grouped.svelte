<script lang="ts">
  // The ones read together: clients per access point, switch, and each access point's channel on its two bands.
  import { tr } from '#lib/language/language.svelte';
  import Series from './Series.svelte';
  let { keys, hours }: { keys: string[]; hours: number } = $props();
  const groups = $derived.by(() => {
    const r: { title: string; l: { key: string; name: string; unit?: string }[]; pct?: boolean }[] = [];
    const cl = keys.flatMap((k) => { const m = /^ap\.([^.]+)\.clients$/.exec(k); return m ? [{ key: k, name: m[1]!, unit: tr('common.v_clients') }] : []; });
    const parts = Math.ceil(cl.length / 4), de = Math.ceil(cl.length / parts); // up to four per chart, which is what can be told apart, and spread evenly: none left alone
    for (let k = 0; k < parts; k++) r.push({ title: parts > 1 ? tr('operations.clientsPerAccessPoint2', { part: k + 1, parts }) : tr('operations.clientsPerAccessPoint'), l: cl.slice(k * de, (k + 1) * de) });
    const sw = [{ key: 'sw.temperature', name: tr('operations.temperature'), unit: '°C' }, { key: 'sw.cpu', name: tr('operations.cpu'), unit: '%' }].filter((x) => keys.includes(x.key));
    if (sw.length) r.push({ title: tr('operations.switchTemperatureCpu'), l: sw });
    const ap = new Map<string, { key: string; name: string; unit: string }[]>();
    for (const k of keys) { const m = /^ap\.([^.]+)\.([0-9.]+)\.channel_utilization$/.exec(k); if (m) ap.set(m[1]!, [...(ap.get(m[1]!) ?? []), { key: k, name: `${m[2]} GHz`, unit: '%' }]); }
    for (const [n, l] of ap) r.push({ title: tr('operations.channelUtilization', { v1: n }), l, pct: true });
    return r;
  });
</script>

<div class="joined">
  {#each groups as g (g.title)}<section><h2>{g.title}</h2>{#key `${hours} ${g.l.map((x) => x.key).join()}`}<Series l={g.l} {hours} range={g.pct ? [0, 100] : undefined} height={10} />{/key}</section>{/each}
</div>

<style>.joined { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 30rem), 1fr)); gap: 3rem clamp(2rem, 4vw, 4.5rem); margin-top: 3.4rem; } h2 { margin-bottom: 1rem; }</style>
