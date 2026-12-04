<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import { page } from '$app/state';
  import { escena } from '#lib/estado/escena.svelte';
  import { sesion } from '#lib/estado/sesion.svelte';
  import { ui } from '#lib/estado/ui.svelte';
  import { vivo } from '#lib/estado/vivo.svelte';
  import { SECCIONES, seccionDe } from '#lib/secciones';
  import { usarSwitch } from '#lib/estado/lecturas';
  import { viajero } from '#lib/movimiento/viajero';
  import Icono from './Icono.svelte';
  const actual = $derived(seccionDe(page.url.pathname)?.ruta);
  const tema = $derived(escena.tema ?? sesion.datos?.preferencias.tema ?? 'oro');
  const sw = usarSwitch();
  let menu = $state(false);
</script>

<svelte:window onkeydown={(e) => { if (e.key === 'Escape') menu = false; }} onclick={(e) => { if (menu && !(e.target as Element).closest('.cuenta')) menu = false; }} />

<header class="barra no-imprime">
  <a class="marca" href="/" aria-label={di('comun.tonatiuhIrCasa')}>
    <img class="solito" src="/marca/sol-{tema}.svg" alt="" width="40" height="40" />
    <img class="palabra" src="/marca/tonatiuh-palabra-{tema}.svg" alt="" height="16" />
  </a>
  <nav class="secciones" aria-label={di('comun.secciones')} {@attach viajero('secciones')}>
    {#each SECCIONES as s (s.ruta)}
      <a href={s.ruta} aria-current={actual === s.ruta ? 'page' : undefined}><Icono n={s.icono} t={22} /><span>{s.nombre}</span></a>
    {/each}
  </nav>
  <div class="fin">
    {#if sw.datos?.sinGuardar}<a class="sin-vivo sin-guardar" href="/red/switch" aria-label={di('comun.switchTieneCambiosSin')} title={di('comun.switchTieneCambiosSin')}><Icono n="guardar" t={16} /><span>{di('comun.switchSinGuardar')}</span></a>{/if}
    {#if !vivo.conectado}<span class="sin-vivo" role="status"><Icono n="aviso" t={16} /><span>{di('comun.sinDatosVivo')}</span></span>{/if}
    <button class="boton plano icono" aria-label={di('comun.buscarMandarCtrlK')} title={di('comun.buscarCtrlK')} onclick={() => (ui.paleta = true)}><Icono n="buscar" /></button>
    <div class="cuenta">
      <button class="boton plano icono" aria-label={di('comun.cuenta', { usuario: sesion.datos?.usuario })} aria-expanded={menu} aria-controls="menu-cuenta" onclick={() => (menu = !menu)}><Icono n="usuario" /></button>
      {#if menu}
        <div class="menu" id="menu-cuenta">
          <p><b>{sesion.datos?.usuario}</b><span class="tenue">{sesion.esAdmin ? di('comun.administra') : di('comun.veTodoCambiaNada')}</span></p>
          <button onclick={() => ui.intentar(() => sesion.preferir({ tema: tema === 'oro' ? 'marfil' : 'oro' }))}><Icono n="sol" t={18} /> {di('comun.tema', { tema: tema === 'oro' ? di('comun.marfil') : di('comun.oro') })}</button>
          <a href="/paneles" onclick={() => (menu = false)}><Icono n="pantalla" t={18} /> {di('comun.misPaneles')}</a>
          <a href="/ajustes" onclick={() => (menu = false)}><Icono n="ajustes" t={18} /> {di('comun.apariencia')}</a>
          <button onclick={() => ui.intentar(() => sesion.salir())}><Icono n="salir" t={18} /> {di('comun.salir')}</button>
        </div>
      {/if}
    </div>
  </div>
</header>

<style>
  .barra { position: sticky; top: 0; z-index: 40; display: grid; grid-template-columns: 1fr auto 1fr; align-items: center; gap: 1.5rem; height: var(--alto-barra); padding: 0 var(--margen); background: linear-gradient(180deg, #08080a 62%, rgb(8 8 10 / 0.9)); }
  .barra::after { content: ''; position: absolute; inset: auto 0 0; height: 1px; background: linear-gradient(90deg, transparent, var(--filo-fuerte) 20%, var(--filo-fuerte) 80%, transparent); }
  .marca { display: flex; align-items: center; gap: 0.85rem; text-decoration: none; justify-self: start; }
  .solito { width: 2.6rem; height: 2.6rem; } .palabra { height: 1rem; width: auto; }
  .secciones { position: relative; --viajero-y: auto auto -0.86rem; display: flex; gap: clamp(0.4rem, 1.2vw, 1.6rem); }
  .secciones a { position: relative; display: flex; align-items: center; min-height: 2.75rem; padding: 0 0.6rem; font: 450 0.98rem var(--titulos); color: var(--t2); text-decoration: none; }
  .secciones a:hover { color: var(--t1); }
  .secciones a :global(svg) { display: none; }
  .secciones a[aria-current] { color: var(--luz); }
  .fin { justify-self: end; display: flex; align-items: center; gap: 0.25rem; }
  .sin-vivo { display: flex; align-items: center; gap: 0.45rem; margin-right: 0.5rem; color: var(--aviso); font-size: 0.82rem; white-space: nowrap; }
  .cuenta { position: relative; }
  .menu { position: absolute; right: 0; top: calc(100% + 0.5rem); width: 16rem; padding: 0.5rem; border: 1px solid var(--filo-fuerte); border-radius: var(--corte); background: var(--fondo-2); box-shadow: 0 24px 60px #000; animation: sube 260ms var(--peso); }
  .menu p { display: grid; margin: 0; padding: 0.6rem 0.75rem 0.8rem; } .menu p span { font-size: 0.82rem; }
  .menu button, .menu a { display: flex; align-items: center; gap: 0.75rem; width: 100%; min-height: 2.75rem; padding: 0 0.75rem; border: 0; background: none; text-align: left; text-decoration: none; cursor: pointer; }
  .menu button:hover, .menu a:hover { background: var(--velo); color: var(--luz); }

  @media (max-width: 1080px) {
    .barra { grid-template-columns: 1fr auto; padding-top: env(safe-area-inset-top); }
    .secciones { position: fixed; z-index: 45; inset: auto 0 0; justify-content: space-around; gap: 0; padding: 0.35rem 0.35rem calc(0.35rem + env(safe-area-inset-bottom)); background: #0a0a0c; border-top: 1px solid var(--filo-fuerte); }
    .secciones a { flex: 1 1 0; min-width: 0; flex-direction: column; justify-content: center; gap: 0.2rem; min-height: 3.4rem; padding: 0; font: 500 0.72rem var(--texto-f); }
    .secciones a :global(svg) { display: block; }
    .secciones { --viajero-y: 0 auto auto; }
  }
  @media (max-width: 420px) { .secciones a { font-size: 0.66rem; } .sin-vivo span { display: none; } }
</style>
