<script lang="ts">
  // A port's two menus. Always complete: what doesn't apply says why.
  import { tr } from '#lib/language/language.svelte';
  import { goto } from '$app/navigation';
  import { page } from '$app/state';
  import { fromSw, chosen, key } from './switches';
  import { api, request, type E } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import Menu, { type Option } from '#lib/components/Menu.svelte';
  import { TEMPLATE } from '#lib/state/progress.svelte';
  import { CONFIGS, uncertain, requestAction, whyNot, QUICK, TEXT, type Name } from './actions';
  import { schedulePath } from './scheduled';
  import { TEMPLATES, templatePath } from './templates';
  let { p, sw, available, noList }: { p: E['Port']; sw: E['Switch']; available?: E['AvailableAction']; noList?: string } = $props();
  // svelte-ignore state_referenced_locally (the port does not change: it is rebuilt per port)
  const port = p.port, portKey = chosen(page.url), r = use(key(`plantillas:${port}`, portKey), () => request(api.GET('/network/switch/ports/{port}/templates', { params: { path: { port }, query: fromSw(portKey) } })), 'plans');
  const options = (l: readonly Name[]): Option[] => l.map((a) => ({ id: a, name: TEXT[a].name, note: uncertain(a, available) ?? TEXT[a].what, danger: TEXT[a].danger, not: whyNot(a, available, noList), run: () => requestAction(a, p, sw, available, portKey) }));
  // A template only opens its dry run: allowed even while something else runs.
  const templates = $derived(TEMPLATES.map((id): Option => {
    const x = r.data?.templates.find((y) => y.id === id);
    return { id, name: x?.name ?? TEMPLATE[id](), note: tr('network.showsWhatWouldChange'), not: x ? x.whyNot : (r.error?.message ?? tr('network.isntKnownYetWhat')), run: () => void goto(templatePath(port, id, portKey)) };
  }));
</script>

<Menu name={tr('network.quickActions')} options={options(QUICK)} />
<Menu name={tr('network.configs')} options={[...options(CONFIGS), ...templates, { id: 'scheduleChange', name: tr('network.schedule2'), note: tr('network.oneActionTime'), not: available ? (available.schedulable?.length ? null : (available.notSchedulable ?? tr('network.switchDoesntAllowRight'))) : (noList ?? tr('network.isntKnownYetWhat')), run: () => void goto(schedulePath(port, portKey)) }]} />
