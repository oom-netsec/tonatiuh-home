<script lang="ts">
  // The month, with what's already there. On screen and on paper it's the same sheet; it's not sent to anyone.
  import { tr } from '#lib/language/language.svelte';
  import { page } from '$app/state';
  import { api, request, type E } from '#lib/api/client';
  import { atAddress } from '#lib/state/address';
  import { use } from '#lib/state/resource.svelte';
  import { dates } from '#lib/format';
  import Load from '#lib/components/Load.svelte';
  import Icon from '#lib/components/Icon.svelte';
  import Title from '#lib/components/Title.svelte';
  import Report from '#lib/operations/Report.svelte';
  const MONTH = /^\d{4}-(0[1-9]|1[0-2])$/, fMonth = dates({ month: 'long', year: 'numeric', timeZone: 'UTC' });
  const r = use('reports', () => request(api.GET('/operations/reports')));
  let requested = $state(MONTH.test(page.url.searchParams.get('month') ?? '') ? page.url.searchParams.get('month')! : '');
  const month = $derived(requested || (r.data?.[0]?.month ?? '')), title = $derived(month ? fMonth.format(new Date(`${month}-15T00:00:00Z`)) : tr('operations.report'));
  type Month = E['Report']['month'];
  const chooses = (m: Month) => { requested = m; atAddress({ month: m }); };
</script>

<Title title={tr('operations.report2', { month: title })} note={tr('operations.whatWasMeasuredHome')}>
  {#snippet actions()}
    {#if r.data?.length}<label><span class="viewer-only">{tr('operations.month2')}</span><select class="field" value={month} onchange={(e) => chooses(e.currentTarget.value)}>{#each r.data as m (m.month)}<option value={m.month}>{fMonth.format(new Date(`${m.month}-15T00:00:00Z`))}{m.complete ? '' : tr('operations.incomplete')}</option>{/each}{#if month && !r.data.some((m) => m.month === month)}<option value={month}>{title}</option>{/if}</select></label>{/if}
    <button class="button" onclick={() => print()}><Icon n="print" t={18} /> {tr('operations.print')}</button>
  {/snippet}
</Title>
<Load {r} shape="figures" empty={tr('operations.noMonthDataYet')}>{#snippet children()}{#if month}{#key month}<Report {month} />{/key}{/if}{/snippet}</Load>
