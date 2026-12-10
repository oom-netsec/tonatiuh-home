<script lang="ts">
  // Las últimas 24 horas, siempre a escala: un hueco es que no hay dato.
  import { tr } from '#lib/language/language.svelte';
  import { FLOORS } from '#lib/home/iso';
  import { hour, moment } from '#lib/format';
  type Band = { since: string; until: string; atHome: boolean; floor: string | null };
  let { l }: { l: Band[] } = $props();
  const DAY = 864e5;
  let now = $state(Date.now()), received = $state(Date.now());
  $effect(() => { void l; now = received = Date.now(); const t = setInterval(() => (now = Date.now()), 60_000); return () => clearInterval(t); });
  const x = (t: string) => Math.max(0, Math.min(100, ((new Date(t).getTime() - (now - DAY)) / DAY) * 100));
  const n = (p: string | null) => FLOORS.findIndex((y) => y.id === p);
  /** Contrato 1.16: lo que ninguna franja cubre no se midió; no es «fuera». Menos de 2 min es el paso entre lecturas. */
  const gaps = $derived.by(() => {
    if (!l.length) return [];
    const r: { since: number; until: number }[] = [];
    let goes = now - DAY;
    for (const t of [...l].sort((a, b) => Date.parse(a.since) - Date.parse(b.since))) {
      const d = Date.parse(t.since);
      if (d - goes > 12e4) r.push({ since: goes, until: d });
      goes = Math.max(goes, Date.parse(t.until));
    }
    if (received - goes > 12e4) r.push({ since: goes, until: received }); // lo que pasó después de pedir la lista no se sabe aún: no es un hueco
    return r;
  });
  const said = $derived([...l.filter((t) => t.atHome).map((t) => tr('devices.a', { floor: floor(t.floor), since: moment(t.since), until: hour(t.until) })), ...gaps.map((h) => tr('devices.noData2', { since: hour(new Date(h.since).toISOString()), until: hour(new Date(h.until).toISOString()) }))].join('; ') || (l.length ? tr('devices.awayAllDay') : tr('devices.noDataLastDay')));
  const floor = (p: string | null) => FLOORS.find((y) => y.id === p)?.title ?? tr('devices.home');
</script>

<div class="line" role="img" aria-label={said}>{#each l as t, ti (ti)}{#if t.atHome}<i class={n(t.floor) < 0 ? 'no-floor' : `p${n(t.floor)}`} style:left="{x(t.since)}%" style:width="max(2px, {x(t.until) - x(t.since)}%)" title={tr('devices.a', { floor: floor(t.floor), since: hour(t.since), until: hour(t.until) })}></i>{:else}<i class="away" style:left="{x(t.since)}%" style:width="max(2px, {x(t.until) - x(t.since)}%)"></i>{/if}{/each}{#each gaps as h, hi (hi)}<i class="gap" style:left="{x(new Date(h.since).toISOString())}%" style:width="max(2px, {x(new Date(h.until).toISOString()) - x(new Date(h.since).toISOString())}%)" title={tr('devices.noData2', { since: hour(new Date(h.since).toISOString()), until: hour(new Date(h.until).toISOString()) })}></i>{/each}{#if !l.length}<span class="nothing">{tr('devices.noData')}</span>{/if}</div>
<div class="axis" aria-hidden="true"><span>{tr('devices.n24HAgo')}</span><span>{tr('devices.n12HAgo')}</span><span>{tr('devices.now')}</span></div>

<style>
  .line { position: relative; height: 1.2rem; border-bottom: 1px solid var(--filo-fuerte); } i { position: absolute; inset-block: 0; background: var(--hondo); } .p1 { background: var(--metal); } .p2 { background: #8fa3b8; } .no-floor { background: none; border: 1px solid var(--hondo); } .away { inset-block: auto 0; height: 2px; background: var(--filo-fuerte); } .gap { background: repeating-linear-gradient(135deg, var(--filo) 0 3px, transparent 3px 7px); } .nothing { font-size: 0.78rem; color: var(--t3); }
  .axis { display: flex; justify-content: space-between; padding-top: 0.3rem; font-size: 0.75rem; color: var(--t3); }
</style>
