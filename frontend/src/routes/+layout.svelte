<script lang="ts">
  import '../app.css';
  import { untrack, type Snippet } from 'svelte';
  import { afterNavigate, goto, onNavigate } from '$app/navigation';
  import { api, pedir } from '#lib/api/cliente';
  import { page } from '$app/state';
  import { di, idioma, REGION } from '#lib/idioma/idioma.svelte';
  import { escena } from '#lib/estado/escena.svelte';
  import { laCasa } from '#lib/casa/maqueta.svelte';
  import { listo } from '#lib/idioma/servidor';
  import { sesion } from '#lib/estado/sesion.svelte';
  import { olvidar } from '#lib/estado/recurso.svelte';
  import { vivo } from '#lib/estado/vivo.svelte';
  import { nivel } from '#lib/estado/nivel.svelte';
  import { ui } from '#lib/estado/ui.svelte';
  import { coreografia, destello, telon } from '#lib/movimiento/coreografia';
  import { seccionDe } from '#lib/secciones';
  import Avisos from '#lib/componentes/Avisos.svelte';
  import Barra from '#lib/componentes/Barra.svelte';
  import Dialogos from '#lib/componentes/Dialogos.svelte';
  import { conDesde } from '#lib/regreso';
  import FichaWifi from '#lib/red/FichaWifi.svelte';
  import EnCurso from '#lib/componentes/EnCurso.svelte';
  import Entrada from '#lib/componentes/Entrada.svelte';
  import Login from '#lib/componentes/Login.svelte';
  import Paleta from '#lib/componentes/Paleta.svelte';

  let { children }: { children: Snippet } = $props();

  const enPared = $derived(page.url.pathname === '/pared'), enAsistente = $derived(page.url.pathname === '/primer-arranque');
  const tema = $derived(escena.tema ?? sesion.datos?.preferencias.tema ?? temaGuardado());
  const yaEntro = () => { try { return sessionStorage.getItem('tonatiuh.entrada') === '1'; } catch { return true; } };
  let entrada = $state(!yaEntro() && !matchMedia('(prefers-reduced-motion: reduce)').matches && location.pathname !== '/pared');
  const finEntrada = () => { entrada = false; try { sessionStorage.setItem('tonatiuh.entrada', '1'); } catch { /* sin almacenamiento: se repetirá */ } };

  function temaGuardado() { try { return localStorage.getItem('tonatiuh.tema') === 'marfil' ? 'marfil' : 'oro'; } catch { return 'oro'; } }
  $effect(() => {
    document.documentElement.dataset.tema = tema;
    if (escena.tema) return; // el de una escena no se recuerda
    try { localStorage.setItem('tonatiuh.tema', tema); } catch { /* solo evita un parpadeo */ }
  });
  $effect(() => {
    document.documentElement.toggleAttribute('data-quieto', nivel.sinMovimiento);
    document.documentElement.dataset.nivel = nivel.actual;
  });
  // El de la cuenta manda; antes de entrar, el de este aparato.
  $effect(() => { const i = sesion.datos?.preferencias.idioma; if (i) untrack(() => void idioma.cambiar(i).catch(() => {})); });
  let hablaba = idioma.actual;
  $effect(() => { const i = idioma.actual; untrack(() => { if (i !== hablaba) { hablaba = i; void listo().then(() => vivo.otroIdioma()); } }); });
  $effect(() => { document.documentElement.lang = REGION[idioma.actual]; });
  $effect(() => { nivel.pared = enPared || sesion.rol === 'pared'; });

  void sesion.mirar();
  // Audit: with the session gone, a PIN or confirm dialog from before has nothing left to do.
  $effect(() => { if (sesion.estado !== 'dentro') untrack(() => { ui.pin = null; ui.confirma = null; }); });
  // Sin sesión y sin primera cuenta: al asistente (contrato 0.1).
  $effect(() => { if (sesion.estado === 'fuera' && !enAsistente) untrack(() => void pedir(api.GET('/primer-arranque')).then((p) => { if (p.pendiente) void goto('/primer-arranque', { replaceState: true }); }, () => {})); });
  $effect(() => {
    if (sesion.estado !== 'dentro') return;
    vivo.empezar();
    return () => { vivo.parar(); olvidar(); };
  });

  onNavigate((nav) => {
    const otra = nav.from?.url.pathname !== nav.to?.url.pathname;
    if (!otra || nivel.sinMovimiento) return;
    coreografia.preparar(nav.to?.url.pathname ?? '');
    // En Base entra solo lo nuevo: fotografiar la pantalla vieja es lo caro en un aparato débil.
    if (nivel.actual === 'base' || !document.startViewTransition) return;
    destello(luz);
    return new Promise((listo) => {
      // Solo se fotografía lo que se va: lo nuevo y la barra quedan vivos y se tocan desde el primer momento.
      const el = contenido;
      if (el) el.style.viewTransitionName = 'vieja';
      const t = document.startViewTransition(async () => { listo(); try { await nav.complete; } finally { if (el) el.style.viewTransitionName = ''; } });
      t.finished.catch(() => {});
      t.ready.then(() => setTimeout(() => t.skipTransition(), 1500), () => {}); // si su salida nunca avisa, lo viejo no se queda encima
    });
  });

  afterNavigate((nav) => {
    escrito = false; // página nueva: nada a medias
    if (nav.from && nav.from.url.pathname !== nav.to?.url.pathname) coreografia.abrir(contenido);
    // Regreso: si se volvió con «←», el scroll de antes, cuando la página ya tenga alto para él.
    let y: number | null = null;
    try { const k = `tonatiuh.scroll:${location.pathname}${location.search}`; if (sessionStorage.getItem('tonatiuh.volver') === `${location.pathname}${location.search}`) { y = Number(sessionStorage.getItem(k)); sessionStorage.removeItem('tonatiuh.volver'); } } catch { /* sin almacenamiento: arriba */ }
    if (y) { const fin = Date.now() + 1500; const va = () => { if (document.documentElement.scrollHeight >= y! + innerHeight || Date.now() > fin) scrollTo(0, y!); else requestAnimationFrame(va); }; requestAnimationFrame(va); }
  });
  /** Un enlace a un equipo lleva de dónde se viene (`desde=`), y el scroll de aquí se guarda para volver. */
  function anotaDesde(ev: MouseEvent) {
    const a = (ev.target as HTMLElement | null)?.closest?.('a');
    if (!a || a.origin !== location.origin) return;
    const aqui = `${location.pathname}${location.search}`, con = conDesde(`${a.pathname}${a.search}`, aqui, location.origin);
    if (!con) return;
    a.href = con;
    try { sessionStorage.setItem(`tonatiuh.scroll:${aqui}`, String(Math.round(scrollY))); } catch { /* sin almacenamiento: sin scroll */ }
  }
  // La primera vez: cuando hay sesión y ya se quitó el telón.
  $effect(() => { if (contenido && sesion.estado === 'dentro' && !entrada) untrack(() => { if (primera) { primera = false; coreografia.preparar(page.url.pathname); coreografia.abrir(contenido); } }); });
  // La pared no navega: su título cae al encender y ahí se cierra la ventana.
  $effect(() => { if (enPared && sesion.estado === 'dentro') coreografia.cerrar(); });
  let primera = true, casco = $state<HTMLElement>(), luz = $state<HTMLElement>(), abriendo = $state(false);
  /** El sol se abre y deja ver la página, que llega mientras tanto. */
  async function alza() {
    if (!casco) return finEntrada();
    abriendo = nivel.actual !== 'base';
    if (contenido) { primera = false; coreografia.preparar(page.url.pathname); coreografia.abrir(contenido); }
    await telon(casco);
    abriendo = false;
    finEntrada();
  }

  /** La casa que llega tarde vuelve a armar solo la página, y no a mitad de un diálogo ni de algo que se escribe. */
  let casaPuesta = $state(untrack(() => laCasa.vuelta)), escrito = false;
  const anotaEscrito = (ev: Event) => { if ((ev.target as HTMLElement | null)?.closest?.('main')) escrito = true; };
  $effect(() => {
    const v = laCasa.vuelta;
    if (v === untrack(() => casaPuesta)) return;
    // Si se escribió algo en esta página (aunque el campo ya no tenga el foco), la casa espera a la siguiente navegación: no se pierde nada.
    const libre = () => !escrito && !document.querySelector('[role=dialog], dialog[open]') && !document.activeElement?.closest('input, textarea, select, [contenteditable]');
    if (libre()) { casaPuesta = v; return; }
    const t = setInterval(() => { if (libre()) { casaPuesta = v; clearInterval(t); } }, 1000);
    return () => clearInterval(t);
  });

  function tecla(e: KeyboardEvent) {
    if (sesion.estado !== 'dentro' || enPared) return;
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') { e.preventDefault(); ui.paleta = !ui.paleta; }
    else if (e.key === '/' && !(e.target as HTMLElement).closest('input, textarea, select, [contenteditable]')) { e.preventDefault(); ui.paleta = true; }
  }
  let contenido = $state<HTMLElement>();
  const titulo = $derived(sesion.estado === 'dentro' ? (seccionDe(page.url.pathname)?.nombre ?? di('comun.tonatiuh')) : di('comun.entrar'));
</script>

<svelte:head><title>{titulo === 'Tonatiuh' ? titulo : `${titulo} · Tonatiuh`}</title></svelte:head>
<svelte:window onkeydown={tecla} onclickcapture={anotaDesde} oninput={anotaEscrito} />

<!-- Otro idioma: todo se vuelve a armar. La casa que llega tarde, solo la página. -->
{#key idioma.actual}
{#if entrada}<Entrada {tema} alAbrir={alza} alTerminar={finEntrada} />{/if}

<div class="casco" class:abriendo bind:this={casco}>
{#if nivel.actual !== 'base'}<div class="luz" aria-hidden="true" bind:this={luz}></div>{/if}
{#if enPared}
  {#key casaPuesta}{@render children()}{/key}
{:else if enAsistente}
  {@render children()}
{:else if sesion.estado === 'dentro'}
  <a class="saltar no-imprime" href="#contenido">{di('comun.saltarContenido')}</a>
  <Barra />
  <main id="contenido" tabindex="-1" bind:this={contenido}>{#key casaPuesta}{@render children()}{/key}</main>
  <Paleta />
{:else if sesion.estado !== 'mirando'}
  <Login {tema} />
{/if}
</div>

{#if sesion.estado === 'dentro'}<EnCurso pared={enPared} />{/if}
<Dialogos />
{#if sesion.estado === 'dentro'}<FichaWifi />{/if}
{/key}
<Avisos />

<style>
  .abriendo { position: relative; z-index: 91; min-height: 100dvh; background: var(--fondo); }
  .luz { position: fixed; z-index: 1; inset: -10% 0 auto; height: 100vh; background: var(--halo) center / 90% 90% no-repeat; opacity: 0; pointer-events: none; }
  main { width: 100%; max-width: 130rem; margin: 0 auto; padding: 0 var(--margen) 3rem; outline: none; }
  @media (max-width: 1080px) { main { padding-bottom: calc(6rem + env(safe-area-inset-bottom)); } }
  .saltar { position: fixed; z-index: 80; left: 1rem; top: -5rem; padding: 0.7rem 1rem; background: var(--fondo-2); border: 1px solid var(--metal); }
  .saltar:focus { top: 1rem; }
</style>
