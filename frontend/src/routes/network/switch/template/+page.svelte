<script lang="ts">
  // Port template: the dry run shows what would change before asking for the PIN.
  import { tr } from '#lib/language/language.svelte';
  import { untrack } from 'svelte';
  import { page } from '$app/state';
  import { api, Failure, request, type E } from '#lib/api/client';
  import { progress, busy, TEMPLATE } from '#lib/state/progress.svelte';
  import { atAddress } from '#lib/state/address';
  import { use } from '#lib/state/resource.svelte';
  import { session } from '#lib/state/session.svelte';
  import { live } from '#lib/state/live.svelte';
  import { date } from '#lib/format';
  import Load from '#lib/components/Load.svelte';
  import Copy from '#lib/components/Copy.svelte';
  import Icon from '#lib/components/Icon.svelte';
  import Title from '#lib/components/Title.svelte';
  import PortPlan from '#lib/network/PortPlan.svelte';
  import { apply, unclosed } from '#lib/network/requestPlan';
  import { TEMPLATES, type Template } from '#lib/network/templates';
  import { withSw, fromSw, chosen, key } from '#lib/network/switches';

  const asks = page.url.searchParams, port = asks.get('port') ?? '', requested = asks.get('template'), sw = chosen(page.url);
  let template = $state<Template>(TEMPLATES.find((x) => x === requested) ?? 'pc');
  const r = use(key(`plantillas:${port}`, sw), () => request(api.GET('/network/switch/ports/{port}/templates', { params: { path: { port }, query: fromSw(sw) } })), 'plans');
  const is = $derived(r.data?.templates.find((x) => x.id === template));
  let description = $state<string | null>(null), vlan = $state<number | null>(null); // null: keep the current value
  const field = (id: 'description' | 'vlan') => is?.fields.find((c) => c.id === id);
  const worth = $derived({ description: description ?? field('description')?.today ?? '', vlan: !field('vlan') ? null : (vlan ?? (Number(field('vlan')?.today) || (field('vlan')?.options?.[0] ?? null))) });
  const bad = $derived.by(() => { const c = field('description'); return !!c && (!worth.description || worth.description.length > (c.max ?? 64) || (!!c.pattern && !new RegExp(c.pattern).test(worth.description))); });

  let s = $state.raw<E['DryRun'] | null>(null), fromWhat = $state(''), error = $state(''), fromTruth = $state(false), reading = $state(false), other = $state(false);
  // Only what was read live is applied, and each read asks the switch for its configuration: done on request, not while typing.
  let turn = 0, wait: ReturnType<typeof setTimeout> | undefined;
  const now = $derived(JSON.stringify([template, worth]));
  async function simulate(read = false) {
    clearTimeout(wait); // what was about to be dry-run is this same thing
    const mine = ++turn, what = now;
    if (bad || !is || is.whyNot) { s = null; error = ''; reading = false; return; }
    if (read) reading = true;
    error = '';
    try {
      const y = await request(api.GET('/network/switch/ports/{port}/dryRun', { params: { path: { port }, query: { template, description: worth.description || undefined, vlan: worth.vlan ?? undefined, read: read || undefined, ...fromSw(sw) } } }));
      if (mine === turn) { s = y; fromWhat = what; }
    } catch (f) { if (mine === turn) { s = null; error = f instanceof Failure ? f.message : tr('common.somethingWentWrong'); fromTruth = f instanceof Failure && f.state === 403; } } finally { if (mine === turn) reading = false; }
  }
  const onDay = $derived(!!s && fromWhat === now && s.fingerprint !== null && !bad);
  const last = $derived(r.data?.last ?? null);
  // Instantly from its event; the rest, with the read.
  let byEvent = $state.raw<E['PlanState'] | null>(null);
  $effect(() => live.al('plan', (x) => { if (x.port === port && x.switch === sw) { byEvent = x; if (x.phase === 'in_progress') other = false; } }));
  $effect(() => { void r.data; untrack(() => (byEvent = null)); }); // the read already has it
  const plan = $derived((progress.rows.find((f) => busy(f.thing) && 'template' in f.thing && f.thing.port === port && f.thing.switch === sw && f.thing.phase === 'in_progress')?.thing as E['PlanState'] | undefined) ?? byEvent ?? last);
  const open = $derived(!!plan && unclosed(plan)), urge = $derived(open && (plan?.phase === 'failed' || plan?.phase === 'review'));
  const inPlan = $derived(!!plan && (plan.phase === 'in_progress' || urge || (!other && !plan.closed && plan.can.length > 0)));
  // While typing it waits; a stale dry run can't be applied while the new one arrives. Only on request: something arriving for the plan doesn't re-read the device.
  const requestable = $derived(!!is && !is.whyNot && !inPlan);
  $effect(() => { void now; const ready = requestable; wait = setTimeout(() => { if (ready) untrack(() => void simulate()); }, 350); return () => clearTimeout(wait); });
  function chooses(id: Template) { template = id; other = true; vlan = null; atAddress({ port, template: id }); }
  const SAYS = { already_set: () => tr('network.alreadyLike'), change: () => tr('network.changes2'), unknown: () => tr('network.unknown') };
  const groups = $derived(s ? (['tonatiuh', 'manual'] as const).map((doneBy) => ({ doneBy, l: s!.lines.filter((x) => x.doneBy === doneBy).sort((a, b) => Number(a.state === 'already_set') - Number(b.state === 'already_set')) })).filter((g) => g.l.length) : []);
  const ownNothing = $derived(!!s && !s.lines.some((x) => x.doneBy === 'tonatiuh' && x.id !== 'on' && x.state !== 'already_set')), isAll = $derived(!!s && s.lines.every((x) => x.state === 'already_set'));
</script>

<Title title={tr('network.inTemplate', { port })} note={tr('network.dryRunFirstNothing')}>
  {#snippet actions()}<a class="button" href={withSw('/network/switch', { port }, sw)}><Icon n="behind" t={18} /> {port}</a>{/snippet}
</Title>
<Load {r} shape="table">
  {#snippet children(d)}
    {#if inPlan && plan}
      <section>
        <div class="head"><h2>{TEMPLATE[plan.template]()}</h2>{#if plan.phase !== 'in_progress' && !urge}<button class="button small" onclick={() => (other = true)}>{tr('network.anotherDryRun')}</button>{/if}</div>
        <PortPlan p={plan} />
      </section>
    {:else}
      <div class="row chooses" role="group" aria-label={tr('network.template')}>{#each d.templates as x (x.id)}<button class="button" aria-pressed={template === x.id} onclick={() => chooses(x.id)}>{x.name}</button>{/each}{#if plan && other && !plan.closed && plan.can.length}<button class="button floorPlan" onclick={() => (other = false)}>{tr('network.seeWhatWasApplied')}</button>{/if}</div>
      {#if is?.whyNot}<p class="note"><Icon n="lock" t={16} /> {is.whyNot}</p>
      {:else if is}
        <form class="fields" onsubmit={(e) => { e.preventDefault(); void simulate(); }}>
          {#each is.fields as c (c.id)}
            {#if c.id === 'description'}<label class="label">{tr('network.description')}<input class="field" value={worth.description} oninput={(e) => (description = e.currentTarget.value)} maxlength={c.max ?? 64} aria-invalid={bad} aria-describedby="ayuda-des" autocomplete="off" spellcheck="false" /><span id="ayuda-des">{tr('network.up64CharactersNo')}</span></label>
            {:else}<label class="label">VLAN<select class="field" value={String(worth.vlan)} onchange={(e) => (vlan = Number(e.currentTarget.value))}>{#each c.options ?? [] as or (or)}<option value={String(or)}>{or}</option>{/each}</select></label>{#if vlan === null && !Number(c.today) && worth.vlan !== null}<p class="note">{tr('network.todayVlanWasntRead', { vlan: worth.vlan })}</p>{/if}{/if}
          {/each}
        </form>
        <div class="head"><h2>{tr('network.dryRun')}</h2>{#if s}<p class="dim">{s.read ? (s.origin === 'now' ? tr('network.readSwitch', { read: date(s.read) }) : tr('network.backupRead', { read: date(s.read) })) : tr('network.configurationHasntRead')}</p>{/if}
            {#if session.can('applyPlan')}<button class="button small" class:main={!!s && s.fingerprint === null} disabled={reading || bad} onclick={() => simulate(true)}><Icon n="search" t={16} /> {reading ? tr('network.loading') : tr('network.readCurrentOne')}</button>{/if}</div>
        {#if error}<p class="warning-t note" role="alert"><Icon n={fromTruth ? 'lock' : 'warning'} t={16} /> <span>{error}{#if fromTruth}. {tr('network.templatesCantAppliedPort')}{:else} <button class="link" onclick={() => simulate()}>{tr('common.retry')}</button>{/if}</span></p>{/if}
        {#if s && s.template === template && !bad}
          <ul class="notices-s">{#each s.notices as a, i (i)}<li class:strong={/\.(power|cuts)$/.test(s.texts?.[`notices.${i}`]?.key ?? '')}><Icon n="warning" t={16} /> {a}</li>{/each}</ul>
          {#each groups as g (g.doneBy)}
            <h3>{g.doneBy === 'tonatiuh' ? tr('network.doneTonatiuh') : tr('network.copy')}</h3>
            <div class="box-table"><table class="table tiles">
              <thead><tr><th>{tr('network.line')}</th><th>{tr('network.before')}</th><th>{tr('network.after')}</th><th>{tr('network.status')}</th></tr></thead>
              <tbody>{#each g.l as x (x.id)}<tr class:calm={x.state === 'already_set'}>
                <td class="main">{x.what}{#if x.id === 'on' && x.state === 'change'}<small>{tr('network.separateLastAfterChecking')}</small>{/if}</td><td data-e={tr('network.before')}><code>{x.before ?? (x.state === 'unknown' ? tr('network.unknown') : '—')}</code></td><td data-e={tr('network.after')}><code>{x.after}</code></td>
                <td data-e={tr('network.status')}><span class="how"><Icon n={x.state === 'already_set' ? 'ok' : x.state === 'change' ? 'arrow' : 'unknown'} t={16} /> {(SAYS[x.state] ?? SAYS.unknown)()}{#if x.reason}<small>{x.reason}</small>{/if}</span></td>
              </tr>{/each}</tbody>
            </table></div>
            {#if g.doneBy === 'manual'}{#if s.copy.length}<p class="dim pastes">{tr('network.pasteSwitchConsoleDoesnt')}</p><Copy text={s.copy.join('\n')} name={tr('network.copy')} /><details class="collapsible"><summary>{tr('network.howPutBackLater')}</summary><Copy text={s.reverse.join('\n')} name={tr('network.howPutBackLater')} /></details>{:else}<p class="t-ok">{tr('network.nothingPaste')}</p>{/if}{/if}
          {/each}
          {#if session.can('applyPlan')}
            <div class="applies"><button class="button main" disabled={!onDay || isAll || open || !!progress.reason} aria-describedby="por-que-aplica" onclick={() => s && apply(s, { description: worth.description || null, vlan: worth.vlan }, () => void simulate(), sw)}>{tr('network.apply')}</button>
              <p class="note" id="por-que-aplica">{progress.reason ?? (open ? tr('network.portPreviousPlanStill') : s.fingerprint === null ? tr('network.applyUseReadCurrent') : isAll ? tr('network.allPlace') : ownNothing ? tr('network.tonatiuhChangesNothingOnly') : tr('network.tonatiuhOnlyChangesOwn'))}</p></div>
          {/if}
        {:else if bad}<p class="note" role="status"><Icon n="warning" t={16} /> {tr('network.writeValidDescriptionSee')}</p>{:else if !error}<p class="empty">{tr('common.loading2')}</p>{/if}
      {/if}
    {/if}
  {/snippet}
</Load>

<style>
  .pastes { margin-top: 0.9rem; } .chooses { margin-bottom: 1.6rem; } .fields { display: flex; flex-wrap: wrap; align-items: flex-start; gap: 1rem 1.6rem; margin-bottom: 1.8rem; } .fields label { flex: 1 1 16rem; max-width: 26rem; }
  .head { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem 1.2rem; margin-bottom: 0.8rem; } .head h2, .head p { margin: 0; }
  .notices-s { margin: 0 0 1.6rem; display: grid; gap: 0.4rem; } .notices-s li { display: flex; gap: 0.6rem; align-items: flex-start; color: var(--t2); } .notices-s .strong { padding: 0.7rem 0.9rem; border: 1px solid #6b352d; color: #ffb3a5; }
  h3 { margin: 2rem 0 0.6rem; } code { font: 400 0.85rem var(--mono); overflow-wrap: anywhere; } .how { display: inline-flex; flex-wrap: wrap; align-items: center; gap: 0.2rem 0.5rem; } small { display: block; flex-basis: 100%; color: var(--t3); font-size: 0.8rem; font-weight: 400; } .calm td { color: var(--t3); }
  .applies { display: flex; flex-wrap: wrap; align-items: center; gap: 0.8rem 1.4rem; margin: 2.2rem 0; } .applies p { margin: 0; flex: 1 1 18rem; }
</style>
