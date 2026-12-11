<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import { api, request, type E } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  let { role = $bindable() }: { role: E['NetworkRole'] } = $props();
  const aps = use('aps', () => request(api.GET('/network/wifi/aps')), 'wifi');
  const id = $props.id();
  // backend/internal/inventory/types.go (the contract doesn't list them)
  const RULES = [['online', tr('devices.onlineAnswers')], ['internet', tr('devices.internetUplink')], ['switch', tr('devices.switch')], ['cameras', tr('devices.cameras')], ['computer', tr('devices.computerReports')], ['printer', tr('devices.inkjetPrinter')], ['fixed', tr('devices.alwaysOk')]] as const;
</script>

<label class="label">{tr('devices.nameWiFiController')} <input class="field" list="aps-{id}" value={role.ap ?? ''} oninput={(e) => (role.ap = e.currentTarget.value.trim() || null)} placeholder={tr('devices.onlyAccessPoints')} /></label>
<datalist id="aps-{id}">{#each aps.data ?? [] as a, ai (ai)}<option value={a.name}></option>{/each}</datalist>
<label class="label">{tr('devices.statusRule')} <select class="field" value={role.rule ?? ''} onchange={(e) => (role.rule = e.currentTarget.value || null)}><option value="">{tr('devices.sameMonitoring')}</option>{#each RULES as [k, t] (k)}<option value={k}>{t}</option>{/each}</select></label>
