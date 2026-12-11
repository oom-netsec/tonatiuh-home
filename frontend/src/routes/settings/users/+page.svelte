<script lang="ts">
  import SortHeader from '#lib/components/SortHeader.svelte';
  import Sort from '#lib/components/Sort.svelte';
  import { Order } from '#lib/components/order.svelte';
  import { tr } from '#lib/language/language.svelte';
  import { api, Failure, request, type E } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import { session } from '#lib/state/session.svelte';
  import { ui } from '#lib/state/ui.svelte';
  import { ago } from '#lib/format';
  import Load from '#lib/components/Load.svelte';
  import Dialog from '#lib/components/Dialog.svelte';
  import Icon from '#lib/components/Icon.svelte';
  import Title from '#lib/components/Title.svelte';
  const r = session.can('listUsers') ? use('users', () => request(api.GET('/settings/users'))) : null; // a reader doesn't even ask
  let open = $state(false), edits = $state.raw<E['User'] | null>(null), errorF = $state('');
  let f = $state({ user: '', name: '', role: 'viewer' as 'admin' | 'viewer', password: '', active: true });
  function openEditor(u: E['User'] | null) { edits = u; f = u ? { user: u.user, name: u.name, role: u.role, password: '', active: u.active } : { user: '', name: '', role: 'viewer', password: '', active: true }; errorF = ''; open = true; }
  function save(ev: SubmitEvent) {
    ev.preventDefault();
    errorF = '';
    const u = edits, { password, ...d } = $state.snapshot(f), body = { ...d, user: d.user.trim(), name: d.name.trim(), ...(password ? { password } : {}) };
    open = false;
    f.password = '';
    ui.pin = { title: u ? tr('settings.change2', { name: u.name }) : tr('settings.createUser'), text: tr('settings.managingUsersRequiresPin'), button: u ? tr('settings.save') : tr('settings.create'), run: async (pin) => {
      const header = { 'X-Pin': pin };
      try {
        if (u) await request(api.PATCH('/settings/users/{user}', { params: { path: { user: u.id }, header }, body })); else await request(api.POST('/settings/users', { params: { header }, body }));
      } catch (x) {
        if (!(x instanceof Failure) || ['pin', 'blocked'].includes(x.code)) throw x; // the PIN dialog says it
        // Audit: the server said no to the data, so back to the form with everything that was typed.
        f.password = password ?? ''; errorF = x.message; open = true;
        return;
      }
      ui.notify(u ? tr('settings.saved') : tr('settings.userCreated'));
      await r?.load();
    } };
  }
  const remove = (u: E['User']) => (ui.pin = { title: tr('settings.delete2', { name: u.name }), text: tr('settings.theyLoseAccessTheir'), button: tr('settings.delete'), danger: true, run: async (pin) => { await request(api.DELETE('/settings/users/{user}', { params: { path: { user: u.id }, header: { 'X-Pin': pin } } })); ui.notify(tr('settings.deleted')); await r?.load(); } });
  const order = new Order<E['User']>('users', { name: (u) => u.name, user: (u) => u.user, role: (u) => u.role, last: (u) => (u.lastLogin ? Date.parse(u.lastLogin) : null) }); // 1.20
</script>

<Title title={tr('settings.users')}>{#snippet actions()}{#if session.isAdmin}<button class="button main" onclick={() => openEditor(null)}><Icon n="more" t={18} /> {tr('settings.createUser')}</button>{/if}{/snippet}</Title>
{#if !r}<p class="empty">{tr('settings.onlyAdministratorsCanSee3')}</p>{:else}
  <Load {r} shape="table">{#snippet children(l)}
    <div class="box-table"><Sort or={order} /><table class="table tiles"><thead><tr><SortHeader or={order} k="name">{tr('settings.name')}</SortHeader><SortHeader or={order} k="user">{tr('settings.user')}</SortHeader><SortHeader or={order} k="role">{tr('settings.role')}</SortHeader><SortHeader or={order} k="last">{tr('settings.lastSign')}</SortHeader><th></th></tr></thead>
      <tbody>{#each order.sort(l) as u (u.id)}<tr><td class="main">{u.name}{#if !u.active}<span class="chip inactive">{tr('settings.noAccess')}</span>{/if}</td><td data-e={tr('settings.user')} class="mono">{u.user}</td><td data-e={tr('settings.role')}>{u.role === 'admin' ? tr('settings.administrator') : tr('settings.seesEverythingChangesNothing')}</td><td data-e={tr('settings.lastSign')}>{ago(u.lastLogin)}</td><td class="right"><div class="row buttons"><button class="button small" onclick={() => openEditor(u)}>{tr('settings.edit')}</button>{#if u.user !== session.data?.user}<button class="button small danger" onclick={() => remove(u)}>{tr('settings.delete')}</button>{/if}</div></td></tr>{/each}</tbody></table></div>
  {/snippet}</Load>
{/if}
<Dialog bind:open title={edits ? tr('settings.change2', { name: edits.name }) : tr('settings.createUser')}>
  <form onsubmit={save} autocomplete="off">
    <label class="label">{tr('settings.name')} <input class="field" bind:value={f.name} required maxlength="60" /></label>
    <label class="label">{tr('settings.user')} <input class="field" bind:value={f.user} required autocapitalize="none" spellcheck="false" autocomplete="off" /></label>
    <label class="label">{tr('settings.role')} <select class="field" bind:value={f.role}><option value="viewer">{tr('settings.seesEverythingChangesNothing')}</option><option value="admin">{tr('settings.administrator')}</option></select></label>
    <label class="label">{edits ? tr('settings.newPasswordLeaveEmpty') : tr('settings.password')} <input class="field" type="password" bind:value={f.password} required={!edits} minlength="12" autocomplete="new-password" /><span>{tr('settings.twelveCharactersMore')}</span></label>
    <label class="checkbox"><input type="checkbox" bind:checked={f.active} /> {tr('settings.canSign')}</label>
    {#if errorF}<p class="field-error" role="alert">{errorF}</p>{/if}
    <div class="dialog-footer"><button type="button" class="button floorPlan" onclick={() => (open = false)}>{tr('settings.cancel')}</button><button class="button main">{tr('settings.continuePin')}</button></div>
  </form>
</Dialog>

<style>form { display: grid; gap: 1rem; } .buttons { justify-content: flex-end; gap: 0.4rem; } .inactive { margin-left: 0.8rem; }</style>
