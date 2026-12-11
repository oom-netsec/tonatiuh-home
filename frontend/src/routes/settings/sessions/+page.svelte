<script lang="ts">
  import SortHeader from '#lib/components/SortHeader.svelte';
  import Sort from '#lib/components/Sort.svelte';
  import { Order } from '#lib/components/order.svelte';
  import { tr } from '#lib/language/language.svelte';
  import { api, request, type E } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import { session } from '#lib/state/session.svelte';
  import { ui } from '#lib/state/ui.svelte';
  import { ago, moment } from '#lib/format';
  import Load from '#lib/components/Load.svelte';
  import Title from '#lib/components/Title.svelte';
  const r = session.can('listSessions') ? use('sessions', () => request(api.GET('/settings/sessions'))) : null; // a reader doesn't even ask
  const close = (s: E['OpenSession']) => (ui.confirms = { title: tr('settings.closeSession'), text: tr('settings.theyLlHaveSign', { user: s.user, device: s.device }), button: tr('settings.closeSession2'), run: async () => { await request(api.DELETE('/settings/sessions/{session}', { params: { path: { session: s.id } } })); await r?.load(); ui.notify(tr('settings.sessionClosed')); } });
  const order = new Order<E['OpenSession']>('sessions', { device: (s) => s.device, user: (s) => s.user, since: (s) => s.since, isOpen: (s) => Date.parse(s.start), last: (s) => (s.last ? Date.parse(s.last) : null) }); // 1.20
</script>

<Title title={tr('settings.sessions')} note={tr('settings.everyDeviceCurrentlySigned')} />
{#if !r}<p class="empty">{tr('settings.onlyAdministratorsCanSee2')}</p>{:else}
  <Load {r} shape="table" empty={tr('settings.noOpenSessions')}>{#snippet children(l)}
    <div class="box-table"><Sort or={order} /><table class="table tiles"><thead><tr><SortHeader or={order} k="device">{tr('settings.device')}</SortHeader><SortHeader or={order} k="user">{tr('settings.user')}</SortHeader><SortHeader or={order} k="since">{tr('settings.since')}</SortHeader><SortHeader or={order} k="isOpen">{tr('settings.opened')}</SortHeader><SortHeader or={order} k="last">{tr('settings.lastUsed')}</SortHeader><th></th></tr></thead>
      <tbody>{#each order.sort(l) as s (s.id)}<tr><td class="main">{s.device}{#if s.current}<span class="chip">{tr('settings.one')}</span>{/if}</td><td data-e={tr('settings.user')}>{s.user}</td><td data-e={tr('settings.since')} class="mono">{s.since}</td><td data-e={tr('settings.opened')}>{moment(s.start)}</td><td data-e={tr('settings.lastUsed')}>{ago(s.last)}</td><td class="right">{#if !s.current}<button class="button small" onclick={() => close(s)}>{tr('settings.close')}</button>{/if}</td></tr>{/each}</tbody></table></div>
  {/snippet}</Load>
{/if}

<style>.chip { margin-left: 0.8rem; }</style>
