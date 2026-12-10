<script lang="ts">
  // Cambios programados de un puerto: próximos y hechos. La hora es la de la casa; `siguiente` la calcula el núcleo.
  import { tr, REGION, language } from '#lib/language/language.svelte';
  import { untrack } from 'svelte';
  import { page } from '$app/state';
  import { api, Failure, request, type E } from '#lib/api/client';
  import { ACTION } from '#lib/state/progress.svelte';
  import { use } from '#lib/state/resource.svelte';
  import { useSwitch, useSwitches } from '#lib/state/readings';
  import { session } from '#lib/state/session.svelte';
  import { ui } from '#lib/state/ui.svelte';
  import { ago } from '#lib/format';
  import Load from '#lib/components/Load.svelte';
  import Icon from '#lib/components/Icon.svelte';
  import Title from '#lib/components/Title.svelte';
  import Runs from '#lib/network/Runs.svelte';
  import { OUTCOME, DAYS, saysWhen as says, dayName } from '#lib/network/scheduled';
  import ChooseSwitch from '#lib/network/ChooseSwitch.svelte';
  import { fromSw, chosen, inPort, key } from '#lib/network/switches';

  type P = E['ScheduledChange'];
  const r = use('scheduledChanges', () => request(api.GET('/scheduledChanges')), 'scheduledChanges'), east = chosen(page.url), disp = use(key('actions', east), () => request(api.GET('/actions', { params: { query: fromSw(east) } })), 'switch'), sw = useSwitch(east), list = useSwitches();
  /** Otro switch se dice por su nombre delante del puerto; el principal, como siempre. */
  const isWhere = (port: string, itemKey?: string) => inPort(port, itemKey ? (list.data?.find((x) => x.key === itemKey)?.name ?? itemKey) : undefined);
  const sends = $derived(session.can('scheduleChange'));
  const active = $derived((r.data?.data ?? []).filter((p) => p.active).sort((a, b) => (a.next ?? '9').localeCompare(b.next ?? '9'))), done = $derived((r.data?.data ?? []).filter((p) => !p.active && !p.toConfirm)), toConfirm = $derived((r.data?.data ?? []).filter((p) => p.toConfirm));
  const here = Intl.DateTimeFormat().resolvedOptions().timeZone;
  /** En la zona de la casa; si no es la de este aparato, lo dice. */
  const inTimezone = (c: string, z: string) => new Intl.DateTimeFormat(REGION[language.current], { weekday: 'long', day: 'numeric', month: 'long', hour: '2-digit', minute: '2-digit', hourCycle: 'h23', timeZone: z, ...(z === here ? {} : { timeZoneName: 'short' }) }).format(new Date(c));

  const what = (p: P) => tr('common.inAction', { action: ACTION[p.action], port: isWhere(p.port, p.switch) }) + (p.value ? `: ${p.value}` : '');
  /** 1.16: una importada con aviso corre solo cuando el dueño la confirma, con PIN y «Entiendo». */
  const confirms = (p: P) => (ui.pin = { title: tr('network.confirmTitle', { what: what(p) }), text: `${says(p.when, p.timezone)}. ${tr('network.theyCameImportWarning')}`, button: tr('network.confirm'), warning: p.warning ?? undefined, danger: !!p.warning,
    run: async (pin, confirmed) => { await request(api.POST('/scheduledChanges/{scheduledChange}/confirm', { params: { header: { 'X-Pin': pin }, path: { scheduledChange: p.id } }, body: { confirmed } })); await r.load(); ui.notify(tr('network.scheduled2')); } });
  const cancels = (p: P) => (ui.confirms = { title: tr('network.cancel2'), text: tr('network.wontDoneAnyMore', { what: what(p) }), button: tr('network.cancel2'), danger: false, run: async () => { await request(api.DELETE('/scheduledChanges/{scheduledChange}', { params: { path: { scheduledChange: p.id } } })); await r.load(); } });

  // --- Crear
  let open = $state(page.url.searchParams.has('port')), port = $state(page.url.searchParams.get('port') ?? ''), action = $state<P['action'] | ''>(''), value = $state(''), type = $state<'once' | 'weekly'>('once'), date = $state(''), hour = $state(''), days = $state<(typeof DAYS)[number][]>([]);
  const ports = $derived((disp.data ?? []).filter((d) => d.port !== null)), de = $derived(ports.find((d) => d.port === port));
  const actions = $derived((de?.schedulable ?? []) as P['action'][]), valueAsks = $derived(action === 'description' || action === 'vlan');
  $effect(() => { if (action && !actions.includes(action)) action = ''; });
  const okValue = $derived(!valueAsks || (action === 'vlan' ? !!value : /^[\x20-\x7e]{0,64}$/.test(value)));
  const full = $derived(!!port && !!action && /^\d\d:\d\d$/.test(hour) && (type === 'once' ? !!date : days.length > 0) && okValue);
  const when = $derived<P['when']>(type === 'once' ? { type, date, hour } : { type, hour, days: DAYS.filter((d) => days.includes(d)) });
  const itemKey = $derived(full ? JSON.stringify([port, action, valueAsks ? value : null, when]) : '');
  let sim = $state.raw<{ key: string; next: string[]; warning: string | null; whyNot: string | null } | null>(null), error = $state('');
  let turn = 0;
  $effect(() => {
    const k = itemKey, mine = ++turn;
    error = '';
    if (!k) { sim = null; return; }
    const t = setTimeout(() => untrack(async () => {
      try {
        const x = await request(api.GET('/scheduledChanges/simulate', { params: { query: { action: action as P['action'], port, value: valueAsks ? value : undefined, type, date: type === 'once' ? date : undefined, hour, days: type === 'weekly' ? when.days!.join(',') : undefined, ...fromSw(east) } } }));
        if (mine === turn) sim = { ...x, key: k };
      } catch (f) { if (mine === turn) { sim = null; error = f instanceof Failure ? f.message : tr('common.somethingWentWrong'); } }
    }), 350);
    return () => clearTimeout(t);
  });
  const ready = $derived(!!sim && sim.key === itemKey && !sim.whyNot && sim.next.length > 0);
  function schedules(ev: SubmitEvent) {
    ev.preventDefault();
    if (!ready || !action) return;
    const a = action, body = { action: a, port, value: valueAsks ? value : null, when, ...fromSw(east) };
    ui.pin = {
      title: tr('network.scheduleTitle', { what: tr('common.inAction', { action: ACTION[a], port: isWhere(port, east) }) + (body.value ? `: ${body.value}` : '') }), text: `${says(when, r.data?.timezone ?? '')}. ${tr('network.timeEverythingCheckedAgain')}`, button: tr('network.schedule'), warning: sim?.warning, danger: !!sim?.warning,
      run: async (pin, confirmed) => { await request(api.POST('/scheduledChanges', { params: { header: { 'X-Pin': pin } }, body: { ...body, confirmed } })); open = false; action = ''; value = date = hour = ''; days = []; await r.load(); ui.notify(tr('network.scheduled2')); },
    };
  }
</script>

{#snippet went(c: E['ScheduledChangeRun'], z: string)}{@const x = OUTCOME[c.result] ?? OUTCOME.not_done}<span class="how {x.class}"><Icon n={x.icon} t={16} /> {x.says()}{#if c.reason && c.result !== 'done'}: {c.reason}{/if} <small>{inTimezone(c.due, z)}</small></span>{/snippet}

<Title title={tr('network.scheduled')} note={tr('network.oneActionPortTime')}>
  {#snippet actions()}{#if sends}<button class="button" aria-expanded={open} onclick={() => (open = !open)}><Icon n="clock" t={18} /> {tr('network.schedule')}</button>{/if}{/snippet}
</Title>
<ChooseSwitch />

{#if sends && open}
  <form class="new" onsubmit={schedules} aria-label={tr('network.schedule')}>
    <label class="label">{tr('network.port2')}<select class="field" bind:value={port} required><option value="">—</option>{#each ports as d (d.port)}<option value={d.port}>{d.port}{sw.data?.ports.find((p) => p.port === d.port)?.description ? `, ${sw.data.ports.find((p) => p.port === d.port)!.description}` : ''}</option>{/each}</select></label>
    <label class="label">{tr('network.whatDoes')}<select class="field" bind:value={action} disabled={!actions.length} required><option value="">—</option>{#each actions as a (a)}<option value={a}>{ACTION[a]}</option>{/each}</select></label>
    {#if action === 'vlan'}<label class="label">VLAN<select class="field" bind:value={value}><option value="">—</option>{#each sw.data?.vlans ?? [] as v (v)}<option>{v}</option>{/each}</select></label>
    {:else if action === 'description'}<label class="label">{tr('network.description')}<input class="field" bind:value={value} maxlength="64" autocomplete="off" aria-invalid={!okValue} /><span>{tr('network.up64CharactersNo')}</span></label>{/if}
    <fieldset><legend>{tr('network.when')}</legend><div class="row"><label class="checkbox"><input type="radio" bind:group={type} value="once" /> {tr('network.once')}</label><label class="checkbox"><input type="radio" bind:group={type} value="weekly" /> {tr('network.everyWeek')}</label></div></fieldset>
    {#if type === 'once'}<label class="label">{tr('network.day')}<input class="field" type="date" bind:value={date} required /></label>
    {:else}<fieldset><legend>{tr('network.days')}</legend><div class="row days">{#each DAYS as d (d)}<label class="checkbox"><input type="checkbox" bind:group={days} value={d} /> {dayName(d)}</label>{/each}</div></fieldset>{/if}
    <label class="label">{tr('network.time')}<input class="field" type="time" bind:value={hour} required /><span>{tr('network.houseTime', { timezone: r.data?.timezone ?? '' })}</span></label>
    <div class="sim" role="status">
      {#if de?.notSchedulable && !actions.length}<p class="note"><Icon n="lock" t={16} /> {de.notSchedulable}</p>
      {:else if error}<p class="warning-t">{error}</p>
      {:else if sim && sim.key === itemKey}
        {#if sim.whyNot}<p class="note"><Icon n="lock" t={16} /> {sim.whyNot}</p>{/if}
        {#if sim.next.length}<p>{tr('network.next')} <b>{inTimezone(sim.next[0]!, r.data?.timezone ?? 'UTC')}</b></p>{#if sim.next.length > 1}<ul class="dim">{#each sim.next.slice(1) as s (s)}<li>{inTimezone(s, r.data?.timezone ?? 'UTC')}</li>{/each}</ul>{/if}{:else}<p class="warning-t">{tr('network.wouldNeverRun')}</p>{/if}
        {#if sim.warning}<p class="note strong"><Icon n="warning" t={16} /> {sim.warning}</p>{/if}
      {/if}
    </div>
    <div class="row"><button class="button main" disabled={!ready}>{tr('network.schedule')}</button><button type="button" class="button floorPlan" onclick={() => (open = false)}>{tr('common.cancel')}</button></div>
  </form>
{/if}

<Load {r} shape="table">
  {#snippet children(d)}
    {#if toConfirm.length}<section aria-labelledby="h-por-confirmar"><h2 id="h-por-confirmar">{tr('network.pendingConfirmation')}</h2><p class="dim">{tr('network.theyCameImportWarning')}</p>
      <ul class="list">{#each toConfirm as p (p.id)}<li>
        <div class="head"><b class="grows">{what(p)}</b><span class="dim">{says(p.when, p.timezone)}</span>{#if sends}<button class="button small" onclick={() => confirms(p)}>{tr('network.confirm')}<span class="viewer-only">: {what(p)}</span></button>{/if}</div>
        {#if p.warning}<p class="note strong"><Icon n="warning" t={16} /> {p.warning}</p>{/if}
      </li>{/each}</ul>
    </section>{/if}
    <section aria-labelledby="h-proximos"><h2 id="h-proximos">{tr('network.upcoming')}</h2>
      {#if !active.length}<p class="empty">{tr('network.nothingScheduled')}</p>{/if}
      <ul class="list">{#each active as p (p.id)}<li>
        <div class="head"><b class="grows">{what(p)}</b><span>{p.next ? inTimezone(p.next, p.timezone) : tr('network.noNextTime')}</span>{#if sends}<button class="button small floorPlan" onclick={() => cancels(p)}>{tr('network.cancel2')}<span class="viewer-only">: {what(p)}</span></button>{/if}</div>
        <p class="dim">{says(p.when, p.timezone)} · {tr('network.scheduled3', { who: p.who, ago: ago(p.created) })}</p>
        {#if p.whyNot}<p class="note"><Icon n="warning" t={16} /> {tr('network.couldntDoneToday', { reason: p.whyNot })}</p>{/if}
        {#if p.last}<p>{tr('network.lastTime')} {@render went(p.last, p.timezone)}</p>{/if}
        <Runs id={p.id} timezone={p.timezone} />
      </li>{/each}</ul>
    </section>
    {#if done.length}<section><h2>{tr('network.finished')}</h2><ul class="list">{#each done as p (p.id)}<li>
      <div class="head"><b class="grows">{what(p)}</b>{#if p.cancelled}<span class="dim">{tr('network.cancelled', { who: p.cancelled.who, when: inTimezone(p.cancelled.when, p.timezone) })}</span>{/if}</div>
      <p class="dim">{says(p.when, p.timezone)} · {tr('network.scheduled3', { who: p.who, ago: ago(p.created) })}</p>
      {#if p.last}<p>{@render went(p.last, p.timezone)}</p>{:else if !p.cancelled}<p class="note"><Icon n="unknown" t={16} /> {tr('network.hasntRun')}</p>{/if}
      <Runs id={p.id} timezone={p.timezone} />
    </li>{/each}</ul></section>{/if}
    <p class="dim-very">{tr('network.activeFit', { n: active.length, max: d.max })}</p>
  {/snippet}
</Load>

<style>
  .new { display: flex; flex-wrap: wrap; align-items: flex-start; gap: 1rem 1.6rem; margin-bottom: 2.6rem; padding: 1.4rem; border: 1px solid var(--filo-fuerte); } .new > .label { flex: 1 1 14rem; max-width: 24rem; } fieldset { flex: 1 1 100%; margin: 0; padding: 0; border: 0; } legend { color: var(--t2); font-size: 0.85rem; } .days { gap: 0.2rem 1.2rem; } .checkbox { text-transform: none; } .sim, .new > .row { flex: 1 1 100%; } .sim { min-height: 1.6rem; } .sim p { margin: 0.3rem 0; } .sim ul { margin: 0.2rem 0; } .strong { color: #ffb3a5; }
  section { margin-bottom: 3rem; } h2 { margin-bottom: 0.6rem; } .list li { padding: 1rem 0; border-bottom: 1px solid var(--filo); } .head { display: flex; flex-wrap: wrap; align-items: center; gap: 0.3rem 1.2rem; } .head b { font-weight: 500; } .list p { margin: 0.3rem 0; } .how { display: inline-flex; flex-wrap: wrap; align-items: center; gap: 0.2rem 0.5rem; } small { color: var(--t3); }
  @media (max-width: 700px) { .head .grows { flex-basis: 100%; } }
</style>
