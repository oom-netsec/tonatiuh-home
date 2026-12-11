<script lang="ts">
  import SortHeader from '#lib/components/SortHeader.svelte';
  import Sort from '#lib/components/Sort.svelte';
  import { Order } from '#lib/components/order.svelte';
  import { tr, language, type Language } from '#lib/language/language.svelte';
  import { api, request, type E } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import { usePanels } from '#lib/state/panels';
  import { session } from '#lib/state/session.svelte';
  import { ui } from '#lib/state/ui.svelte';
  import { ago, moment } from '#lib/format';
  import Load from '#lib/components/Load.svelte';
  import Copy from '#lib/components/Copy.svelte';
  import Dialog from '#lib/components/Dialog.svelte';
  import Icon from '#lib/components/Icon.svelte';
  import Title from '#lib/components/Title.svelte';
  const r = session.can('listWallKeys') ? use('walls', () => request(api.GET('/settings/walls'))) : null; // a reader doesn't even ask
  const rP = usePanels();
  const panel = (k: E['WallKey'], id: string) => ui.attempt(async () => { await request(api.PUT('/settings/walls/{key}/panel', { params: { path: { key: k.id } }, body: { panel: id || null } })); await r?.load(); }, tr('settings.done'));
  let name = $state(''), speaks = $state<Language>(language.current), key = $state('');
  const link = $derived(`${location.origin}/wall#key=${key}`);
  function create(ev: SubmitEvent) {
    ev.preventDefault();
    const n = name.trim();
    ui.pin = { title: tr('settings.key', { v1: n }), text: tr('settings.displayWillAbleSee'), button: tr('settings.createKey'), run: async (pin) => { const x = await request(api.POST('/settings/walls', { params: { header: { 'X-Pin': pin } }, body: { name: n, language: speaks } })); key = x.key; name = ''; await r?.load(); } };
  }
  const revoke = (k: E['WallKey']) => (ui.pin = { title: tr('settings.revoke2', { name: k.name }), text: tr('settings.displayLosesAccessHouse'), button: tr('settings.revoke'), danger: true, run: async (pin) => { await request(api.DELETE('/settings/walls/{key}', { params: { path: { key: k.id }, header: { 'X-Pin': pin } } })); ui.notify(tr('settings.revoked')); await r?.load(); } });
  const order = new Order<E['WallKey']>('wall', { screen: (k) => k.name, language: (k) => k.language, created: (k) => Date.parse(k.created), panel: (k) => k.panel, last: (k) => (k.last ? Date.parse(k.last) : null) }); // 1.20
</script>

<Title title={tr('settings.wallDisplay2')} note={tr('settings.oneKeyPerDisplay')} />
{#if !r}<p class="empty">{tr('settings.onlyAdministratorsCanSee')}</p>{:else}
  <form class="row" onsubmit={create}><label class="grows"><span class="viewer-only">{tr('settings.displayName')}</span><input class="field" bind:value={name} maxlength="40" placeholder={tr('settings.displayNameExampleLiving')} required /></label><label><span class="viewer-only">{tr('settings.language')}</span><select class="field" bind:value={speaks}><option value="es" lang="es">{tr('settings.espaOl')}</option><option value="en" lang="en">{tr('settings.english')}</option></select></label><button class="button main" disabled={!name.trim()}><Icon n="key" t={18} /> {tr('settings.createKey')}</button></form>
  <Load {r} shape="table" empty={tr('settings.noDisplayHasKey')}>{#snippet children(l)}
    <div class="box-table"><Sort or={order} /><table class="table tiles"><thead><tr><SortHeader or={order} k="screen">{tr('settings.display')}</SortHeader><SortHeader or={order} k="language">{tr('settings.language')}</SortHeader><SortHeader or={order} k="created">{tr('settings.created')}</SortHeader><SortHeader or={order} k="panel">{tr('settings.panel')}</SortHeader><SortHeader or={order} k="last">{tr('settings.lastUsed')}</SortHeader><th></th></tr></thead><tbody>{#each order.sort(l) as k (k.id)}<tr><td class="main">{k.name}</td><td data-e={tr('settings.language')}>{k.language === 'en' ? tr('settings.english') : tr('settings.espaOl')}</td><td data-e={tr('settings.created')}>{moment(k.created)}</td><td data-e={tr('settings.panel')}><select class="field" aria-label={tr('settings.panel2', { name: k.name })} value={k.panel ?? ''} onchange={(e) => panel(k, e.currentTarget.value)}><option value="">{tr('settings.usualScreen')}</option>{#each rP.data?.panels ?? [] as p (p.id)}<option value={p.id}>{p.name}</option>{/each}{#if k.panel && !rP.data?.panels.some((p) => p.id === k.panel)}<option value={k.panel}>{tr('settings.oneAnotherAccount')}</option>{/if}</select></td><td data-e={tr('settings.lastUsed')}>{ago(k.last)}</td><td class="right"><button class="button small danger" onclick={() => revoke(k)}>{tr('settings.revoke')}</button></td></tr>{/each}</tbody></table></div>
  {/snippet}</Load>
{/if}
<Dialog open={!!key} title={tr('settings.keyCreated')} width="40rem" onClose={() => (key = '')}>
  <p>{tr('settings.shownOnlyOnceOpen')}</p>
  <Copy text={link} />
  <div class="dialog-footer"><button class="button main" onclick={() => (key = '')}>{tr('settings.iHave')}</button></div>
</Dialog>

<style>form { max-width: 44rem; margin-bottom: 2rem; }</style>
