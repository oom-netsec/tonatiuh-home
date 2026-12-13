<script lang="ts">
  import { language, tr } from '#lib/language/language.svelte';
  import { page } from '$app/state';
  import { scene } from '#lib/state/scene.svelte';
  import { session } from '#lib/state/session.svelte';
  import { ui } from '#lib/state/ui.svelte';
  import { live } from '#lib/state/live.svelte';
  import { SECTIONS, sectionOf } from '#lib/sections';
  import { useSwitch } from '#lib/state/readings';
  import { traveler } from '#lib/motion/traveler';
  import { api, request } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import { helpUrl, repoHelpUrl, type DocsBases } from '#lib/help';
  import Icon from './Icon.svelte';
  const current = $derived(sectionOf(page.url.pathname)?.path);
  const theme = $derived(scene.theme ?? session.data?.preferences.theme ?? 'gold');
  const sw = useSwitch();
  let menu = $state(false);
  // Help: the screen's page of the docs, pinned to the running version (a development build has no address: no link).
  const rA = use('about', () => request(api.GET('/settings/about')));
  const help = $derived(helpUrl((rA.data ?? {}) as DocsBases, page.url.pathname, language.current));
  const repoHelp = $derived(repoHelpUrl((rA.data ?? {}) as DocsBases, page.url.pathname, language.current));
</script>

<svelte:window onkeydown={(e) => { if (e.key === 'Escape') menu = false; }} onclick={(e) => { if (menu && !(e.target as Element).closest('.account')) menu = false; }} />

<header class="bar no-print">
  <a class="brand" href="/" aria-label={tr('common.tonatiuhGoHome')}>
    <img class="alone" src="/brand/sol-{theme}.svg" alt="" width="40" height="40" />
    <img class="word" src="/brand/tonatiuh-word-{theme}.svg" alt="" height="16" />
  </a>
  <nav class="sections" aria-label={tr('common.sections')} {@attach traveler('sections')}>
    {#each SECTIONS as s (s.path)}
      <a href={s.path} aria-current={current === s.path ? 'page' : undefined}><Icon n={s.icon} t={22} /><span>{s.name}</span></a>
    {/each}
  </nav>
  <div class="end">
    {#if sw.data?.unsaved}<a class="no-live sin-guardar" href="/network/switch" aria-label={tr('common.switchHasUnsavedChanges')} title={tr('common.switchHasUnsavedChanges')}><Icon n="save" t={16} /><span>{tr('common.switchNotSaved')}</span></a>{/if}
    {#if !live.connected}<span class="no-live" role="status"><Icon n="warning" t={16} /><span>{tr('common.noLiveData')}</span></span>{/if}
    <button class="button floorPlan icon" aria-label={tr('common.searchCommandsCtrlK')} title={tr('common.searchCtrlK')} onclick={() => (ui.palette = true)}><Icon n="search" /></button>
    <div class="account">
      <button class="button floorPlan icon" aria-label={tr('common.account', { user: session.data?.user })} aria-expanded={menu} aria-controls="menu-cuenta" onclick={() => (menu = !menu)}><Icon n="user" /></button>
      {#if menu}
        <div class="menu" id="menu-cuenta">
          <p><b>{session.data?.user}</b><span class="dim">{session.isAdmin ? tr('common.administrator') : tr('common.seesEverythingChangesNothing')}</span></p>
          <button onclick={() => ui.attempt(() => session.prefer({ theme: theme === 'gold' ? 'ivory' : 'gold' }))}><Icon n="sun" t={18} /> {tr('common.topic', { theme: theme === 'gold' ? tr('common.ivory') : tr('common.gold') })}</button>
          <a href="/panels" onclick={() => (menu = false)}><Icon n="screen" t={18} /> {tr('common.myPanels')}</a>
          <a href="/settings" onclick={() => (menu = false)}><Icon n="settings" t={18} /> {tr('common.appearance')}</a>
          {#if help}<a href={help} target="_blank" rel="noopener noreferrer" onclick={() => (menu = false)}><Icon n="book" t={18} /> {tr('common.help')} <span class="viewer-only">{tr('common.opensNewTab')}</span></a>{/if}
          {#if repoHelp}<a href={repoHelp} target="_blank" rel="noopener noreferrer" onclick={() => (menu = false)}><Icon n="book" t={18} /> {tr('common.docsInRepository')} <span class="viewer-only">{tr('common.opensNewTab')}</span></a>{/if}
          <button onclick={() => ui.attempt(() => session.logout())}><Icon n="logout" t={18} /> {tr('common.signOut')}</button>
        </div>
      {/if}
    </div>
  </div>
</header>

<style>
  .bar { position: sticky; top: 0; z-index: 40; display: grid; grid-template-columns: 1fr auto 1fr; align-items: center; gap: 1.5rem; height: var(--bar-height); padding: 0 var(--gutter); background: linear-gradient(180deg, #08080a 62%, rgb(8 8 10 / 0.9)); }
  .bar::after { content: ''; position: absolute; inset: auto 0 0; height: 1px; background: linear-gradient(90deg, transparent, var(--edge-strong) 20%, var(--edge-strong) 80%, transparent); }
  .brand { display: flex; align-items: center; gap: 0.85rem; text-decoration: none; justify-self: start; }
  .alone { width: 2.6rem; height: 2.6rem; } .word { height: 1rem; width: auto; }
  .sections { position: relative; --traveler-y: auto auto -0.86rem; display: flex; gap: clamp(0.4rem, 1.2vw, 1.6rem); }
  .sections a { position: relative; display: flex; align-items: center; min-height: 2.75rem; padding: 0 0.6rem; font: 450 0.98rem var(--headings); color: var(--t2); text-decoration: none; }
  .sections a:hover { color: var(--t1); }
  .sections a :global(svg) { display: none; }
  .sections a[aria-current] { color: var(--light); }
  .end { justify-self: end; display: flex; align-items: center; gap: 0.25rem; }
  .no-live { display: flex; align-items: center; gap: 0.45rem; margin-right: 0.5rem; color: var(--warning); font-size: 0.82rem; white-space: nowrap; }
  .account { position: relative; }
  .menu { position: absolute; right: 0; top: calc(100% + 0.5rem); width: 16rem; padding: 0.5rem; border: 1px solid var(--edge-strong); border-radius: var(--cut); background: var(--bg-2); box-shadow: 0 24px 60px #000; animation: sube 260ms var(--ease); }
  .menu p { display: grid; margin: 0; padding: 0.6rem 0.75rem 0.8rem; } .menu p span { font-size: 0.82rem; }
  .menu button, .menu a { display: flex; align-items: center; gap: 0.75rem; width: 100%; min-height: 2.75rem; padding: 0 0.75rem; border: 0; background: none; text-align: left; text-decoration: none; cursor: pointer; }
  .menu button:hover, .menu a:hover { background: var(--veil); color: var(--light); }

  @media (max-width: 1080px) {
    .bar { grid-template-columns: 1fr auto; padding-top: env(safe-area-inset-top); }
    .sections { position: fixed; z-index: 45; inset: auto 0 0; justify-content: space-around; gap: 0; padding: 0.35rem 0.35rem calc(0.35rem + env(safe-area-inset-bottom)); background: #0a0a0c; border-top: 1px solid var(--edge-strong); }
    .sections a { flex: 1 1 0; min-width: 0; flex-direction: column; justify-content: center; gap: 0.2rem; min-height: 3.4rem; padding: 0; font: 500 0.72rem var(--text-font); }
    .sections a :global(svg) { display: block; }
    .sections { --traveler-y: 0 auto auto; }
  }
  @media (max-width: 420px) { .sections a { font-size: 0.66rem; } .no-live span { display: none; } }
</style>
