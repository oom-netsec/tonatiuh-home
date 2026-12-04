<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import { Falla } from '#lib/api/cliente';
  import { sesion } from '#lib/estado/sesion.svelte';
  let { tema }: { tema: 'oro' | 'marfil' } = $props();
  let usuario = $state(''), contrasena = $state(''), error = $state(''), ocupado = $state(false);

  async function entrar(e: SubmitEvent) {
    e.preventDefault();
    if (ocupado) return;
    ocupado = true;
    error = '';
    try { await sesion.entrar(usuario.trim(), contrasena); } catch (f) {
      error = f instanceof Falla ? (f.estado === 429 ? di('comun.demasiadosIntentosEsperaMomento') : f.message) : di('comun.algoFallo');
    } finally { contrasena = ''; ocupado = false; }
  }
</script>

<main>
  <div class="alba" aria-hidden="true"></div>
  <section class="llega">
    <img class="sol" src="/marca/sol-{tema}.svg" alt="" width="160" height="160" />
    <h1><img src="/marca/tonatiuh-palabra-{tema}.svg" alt={di('comun.tonatiuh')} /></h1>
    <hr class="horizonte" />
    {#if sesion.estado === 'sin_red'}
      <p class="tenue" role="alert">{di('comun.redCasaSigueFuncionando', { motivo: sesion.motivo || di('comun.tonatiuhContesta') })}</p>
      <button class="boton principal" onclick={() => sesion.mirar()}>{di('comun.reintentar')}</button>
    {:else}
      <form onsubmit={entrar}>
        <label class="etiqueta">{di('comun.usuario')} <input class="campo" bind:value={usuario} autocomplete="username" autocapitalize="none" spellcheck="false" required /></label>
        <label class="etiqueta">{di('comun.contrasena2')} <input class="campo" type="password" bind:value={contrasena} autocomplete="current-password" required /></label>
        {#if error}<p class="error-campo" role="alert">{error}</p>{/if}
        <button class="boton principal" disabled={ocupado}>{ocupado ? di('comun.entrando') : di('comun.entrar')}</button>
      </form>
    {/if}
  </section>
</main>

<style>
  main { position: relative; display: grid; place-items: center; min-height: 100dvh; padding: 2rem var(--margen); overflow: hidden; }
  .alba { position: absolute; left: 50%; top: 50%; width: min(78rem, 180vw); aspect-ratio: 1.5; translate: -50% -66%; background: var(--halo) center / 100% 100% no-repeat; opacity: 0.55; pointer-events: none; }
  section { position: relative; display: grid; justify-items: center; gap: 1.6rem; width: min(22rem, 100%); text-align: center; }
  .sol { width: 9rem; height: 9rem; }
  h1 { width: 100%; } h1 img { display: block; width: 100%; }
  hr { width: 150%; }
  form { display: grid; gap: 1.1rem; width: 100%; text-align: left; }
  form .boton { margin-top: 0.4rem; min-height: 3.1rem; }
</style>
