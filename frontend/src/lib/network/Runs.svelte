<script lang="ts">
  // How a scheduled change has gone. Requested only when opened.
  import { tr, language, REGION } from '#lib/language/language.svelte';
  import { api, request, type E } from '#lib/api/client';
  import { Pages } from '#lib/state/pages.svelte';
  import Icon from '#lib/components/Icon.svelte';
  import Footer from '#lib/components/Footer.svelte';
  import { OUTCOME } from './scheduled';
  let { id, timezone }: { id: string; timezone: string } = $props();
  const p = new Pages<E['ScheduledChangeRun']>((cursor) => request(api.GET('/scheduledChanges/{scheduledChange}/runs', { params: { path: { scheduledChange: id }, query: { limit: 30, cursor } } })));
  const f = (c: string) => new Intl.DateTimeFormat(REGION[language.current], { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit', hourCycle: 'h23', timeZone: timezone, ...(timezone === Intl.DateTimeFormat().resolvedOptions().timeZone ? {} : { timeZoneName: 'short' }) }).format(new Date(c)); // in another time zone, it names it
</script>

<details class="collapsible" ontoggle={(e) => { if (e.currentTarget.open && !p.ready) void p.begin(); }}>
  <summary>{tr('network.howHasGone')}</summary>
  <ul>{#each p.data as c, ci (ci)}{@const x = OUTCOME[c.result] ?? OUTCOME.not_done}<li><time class="nums dim">{f(c.due)}</time> <span class={x.class}><Icon n={x.icon} t={15} /> {x.says()}</span>{#if c.reason && c.result !== 'done'} <span class="dim">{c.reason}</span>{/if}</li>{/each}</ul>
  <Footer {p} empty={tr('network.hasntRun')} />
</details>

<style>li { display: flex; flex-wrap: wrap; align-items: center; gap: 0.2rem 1rem; padding: 0.45rem 0; border-bottom: 1px solid var(--edge); } span { display: inline-flex; align-items: center; gap: 0.4rem; } time { min-width: 8rem; }</style>
