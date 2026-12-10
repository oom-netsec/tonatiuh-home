<script lang="ts">
  import '../app.css';
  import '#lib/storage-moves';
  import { untrack, type Snippet } from 'svelte';
  import { afterNavigate, goto, onNavigate } from '$app/navigation';
  import { api, request } from '#lib/api/client';
  import { page } from '$app/state';
  import { tr, language, REGION } from '#lib/language/language.svelte';
  import { scene } from '#lib/state/scene.svelte';
  import { homeLayout } from '#lib/home/layout.svelte';
  import { ready } from '#lib/language/serverTexts';
  import { session } from '#lib/state/session.svelte';
  import { forget } from '#lib/state/resource.svelte';
  import { live } from '#lib/state/live.svelte';
  import { level } from '#lib/state/level.svelte';
  import { ui } from '#lib/state/ui.svelte';
  import { choreography, flash, curtain } from '#lib/motion/choreography';
  import { sectionOf } from '#lib/sections';
  import Notices from '#lib/components/Notices.svelte';
  import Bar from '#lib/components/Bar.svelte';
  import Dialogs from '#lib/components/Dialogs.svelte';
  import { withSince } from '#lib/back';
  import WifiClientDetail from '#lib/network/WifiClientDetail.svelte';
  import InProgress from '#lib/components/InProgress.svelte';
  import Intro from '#lib/components/Intro.svelte';
  import Login from '#lib/components/Login.svelte';
  import Palette from '#lib/components/Palette.svelte';

  let { children }: { children: Snippet } = $props();

  const inWall = $derived(page.url.pathname === '/wall'), inWizard = $derived(page.url.pathname === '/first-run');
  const theme = $derived(scene.theme ?? session.data?.preferences.theme ?? savedTopic());
  const alreadyEntered = () => { try { return sessionStorage.getItem('tonatiuh.intro') === '1'; } catch { return true; } };
  let entrance = $state(!alreadyEntered() && !matchMedia('(prefers-reduced-motion: reduce)').matches && location.pathname !== '/wall');
  const inEnd = () => { entrance = false; try { sessionStorage.setItem('tonatiuh.intro', '1'); } catch { /* sin almacenamiento: se repetirá */ } };

  function savedTopic() { try { return localStorage.getItem('tonatiuh.theme') === 'ivory' ? 'ivory' : 'gold'; } catch { return 'gold'; } }
  $effect(() => {
    document.documentElement.dataset.theme = theme;
    if (scene.theme) return; // el de una escena no se recuerda
    try { localStorage.setItem('tonatiuh.theme', theme); } catch { /* solo evita un parpadeo */ }
  });
  $effect(() => {
    document.documentElement.toggleAttribute('data-still', level.noMotion);
    document.documentElement.dataset.level = level.current;
  });
  // El de la cuenta manda; antes de entrar, el de este aparato.
  $effect(() => { const i = session.data?.preferences.language; if (i) untrack(() => void language.change(i).catch(() => {})); });
  let spoke = language.current;
  $effect(() => { const i = language.current; untrack(() => { if (i !== spoke) { spoke = i; void ready().then(() => live.otherLanguage()); } }); });
  $effect(() => { document.documentElement.lang = REGION[language.current]; });
  $effect(() => { level.wall = inWall || session.role === 'wall'; });

  void session.look();
  // Audit: with the session gone, a PIN or confirm dialog from before has nothing left to do.
  $effect(() => { if (session.state !== 'inside') untrack(() => { ui.pin = null; ui.confirms = null; }); });
  // Sin sesión y sin primera cuenta: al asistente (contrato 0.1).
  $effect(() => { if (session.state === 'away' && !inWizard) untrack(() => void request(api.GET('/first-run')).then((p) => { if (p.pending) void goto('/first-run', { replaceState: true }); }, () => {})); });
  $effect(() => {
    if (session.state !== 'inside') return;
    live.begin();
    return () => { live.stop(); forget(); };
  });

  onNavigate((nav) => {
    const other = nav.from?.url.pathname !== nav.to?.url.pathname;
    if (!other || level.noMotion) return;
    choreography.prepare(nav.to?.url.pathname ?? '');
    // En Base entra solo lo nuevo: fotografiar la pantalla vieja es lo caro en un aparato débil.
    if (level.current === 'base' || !document.startViewTransition) return;
    flash(light);
    return new Promise((ready) => {
      // Solo se fotografía lo que se va: lo nuevo y la barra quedan vivos y se tocan desde el primer momento.
      const el = content;
      if (el) el.style.viewTransitionName = 'old';
      const t = document.startViewTransition(async () => { ready(); try { await nav.complete; } finally { if (el) el.style.viewTransitionName = ''; } });
      t.finished.catch(() => {});
      t.ready.then(() => setTimeout(() => t.skipTransition(), 1500), () => {}); // si su salida nunca avisa, lo viejo no se queda encima
    });
  });

  afterNavigate((nav) => {
    written = false; // página nueva: nada a medias
    if (nav.from && nav.from.url.pathname !== nav.to?.url.pathname) choreography.open(content);
    // Regreso: si se volvió con «←», el scroll de antes, cuando la página ya tenga alto para él.
    let y: number | null = null;
    try { const k = `tonatiuh.scroll:${location.pathname}${location.search}`; if (sessionStorage.getItem('tonatiuh.back') === `${location.pathname}${location.search}`) { y = Number(sessionStorage.getItem(k)); sessionStorage.removeItem('tonatiuh.back'); } } catch { /* sin almacenamiento: arriba */ }
    if (y) { const end = Date.now() + 1500; const goes = () => { if (document.documentElement.scrollHeight >= y! + innerHeight || Date.now() > end) scrollTo(0, y!); else requestAnimationFrame(goes); }; requestAnimationFrame(goes); }
  });
  /** Un enlace a un equipo lleva de dónde se viene (`desde=`), y el scroll de aquí se guarda para volver. */
  function recordsSince(ev: MouseEvent) {
    const a = (ev.target as HTMLElement | null)?.closest?.('a');
    if (!a || a.origin !== location.origin) return;
    const here = `${location.pathname}${location.search}`, withIt = withSince(`${a.pathname}${a.search}`, here, location.origin);
    if (!withIt) return;
    a.href = withIt;
    try { sessionStorage.setItem(`tonatiuh.scroll:${here}`, String(Math.round(scrollY))); } catch { /* sin almacenamiento: sin scroll */ }
  }
  // La primera vez: cuando hay sesión y ya se quitó el telón.
  $effect(() => { if (content && session.state === 'inside' && !entrance) untrack(() => { if (first) { first = false; choreography.prepare(page.url.pathname); choreography.open(content); } }); });
  // La pared no navega: su título cae al encender y ahí se cierra la ventana.
  $effect(() => { if (inWall && session.state === 'inside') choreography.close(); });
  let first = true, shell = $state<HTMLElement>(), light = $state<HTMLElement>(), opening = $state(false);
  /** El sol se abre y deja ver la página, que llega mientras tanto. */
  async function rise() {
    if (!shell) return inEnd();
    opening = level.current !== 'base';
    if (content) { first = false; choreography.prepare(page.url.pathname); choreography.open(content); }
    await curtain(shell);
    opening = false;
    inEnd();
  }

  /** La casa que llega tarde vuelve a armar solo la página, y no a mitad de un diálogo ni de algo que se escribe. */
  let setHome = $state(untrack(() => homeLayout.round)), written = false;
  const writtenRecords = (ev: Event) => { if ((ev.target as HTMLElement | null)?.closest?.('main')) written = true; };
  $effect(() => {
    const v = homeLayout.round;
    if (v === untrack(() => setHome)) return;
    // Si se escribió algo en esta página (aunque el campo ya no tenga el foco), la casa espera a la siguiente navegación: no se pierde nada.
    const free = () => !written && !document.querySelector('[role=dialog], dialog[open]') && !document.activeElement?.closest('input, textarea, select, [contenteditable]');
    if (free()) { setHome = v; return; }
    const t = setInterval(() => { if (free()) { setHome = v; clearInterval(t); } }, 1000);
    return () => clearInterval(t);
  });

  function moveByKey(e: KeyboardEvent) {
    if (session.state !== 'inside' || inWall) return;
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') { e.preventDefault(); ui.palette = !ui.palette; }
    else if (e.key === '/' && !(e.target as HTMLElement).closest('input, textarea, select, [contenteditable]')) { e.preventDefault(); ui.palette = true; }
  }
  let content = $state<HTMLElement>();
  const title = $derived(session.state === 'inside' ? (sectionOf(page.url.pathname)?.name ?? tr('common.tonatiuh')) : tr('common.sign'));
</script>

<svelte:head><title>{title === 'Tonatiuh' ? title : `${title} · Tonatiuh`}</title></svelte:head>
<svelte:window onkeydown={moveByKey} onclickcapture={recordsSince} oninput={writtenRecords} />

<!-- Otro idioma: todo se vuelve a armar. La casa que llega tarde, solo la página. -->
{#key language.current}
{#if entrance}<Intro {theme} onOpen={rise} onFinish={inEnd} />{/if}

<div class="casco" class:opening bind:this={shell}>
{#if level.current !== 'base'}<div class="light" aria-hidden="true" bind:this={light}></div>{/if}
{#if inWall}
  {#key setHome}{@render children()}{/key}
{:else if inWizard}
  {@render children()}
{:else if session.state === 'inside'}
  <a class="skip no-print" href="#contenido">{tr('common.skipContent')}</a>
  <Bar />
  <main id="contenido" tabindex="-1" bind:this={content}>{#key setHome}{@render children()}{/key}</main>
  <Palette />
{:else if session.state !== 'checking'}
  <Login {theme} />
{/if}
</div>

{#if session.state === 'inside'}<InProgress wall={inWall} />{/if}
<Dialogs />
{#if session.state === 'inside'}<WifiClientDetail />{/if}
{/key}
<Notices />

<style>
  .opening { position: relative; z-index: 91; min-height: 100dvh; background: var(--fondo); }
  .light { position: fixed; z-index: 1; inset: -10% 0 auto; height: 100vh; background: var(--halo) center / 90% 90% no-repeat; opacity: 0; pointer-events: none; }
  main { width: 100%; max-width: 130rem; margin: 0 auto; padding: 0 var(--margen) 3rem; outline: none; }
  @media (max-width: 1080px) { main { padding-bottom: calc(6rem + env(safe-area-inset-bottom)); } }
  .skip { position: fixed; z-index: 80; left: 1rem; top: -5rem; padding: 0.7rem 1rem; background: var(--fondo-2); border: 1px solid var(--metal); }
  .skip:focus { top: 1rem; }
</style>
