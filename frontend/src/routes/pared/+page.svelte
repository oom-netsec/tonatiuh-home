<script lang="ts">
  // Pantalla de pared: sin botones, siempre en Base. La llave llega en el fragmento (#llave=…), que nunca viaja al servidor en la dirección.
  import { di } from '#lib/idioma/idioma.svelte';
  import { onMount, untrack } from 'svelte';
  import { updated } from '$app/state';
  import { Falla } from '#lib/api/cliente';
  import { sesion } from '#lib/estado/sesion.svelte';
  import Pared from '#lib/casa/Pared.svelte';
  import { idioma } from '#lib/idioma/idioma.svelte';
  // El panel trae los textos de todas las secciones: solo se baja si es una pared, y con ellos.
  const conPanel = () => idioma.traer('resto').then(() => import('#lib/paneles/ParedPanel.svelte'));
  let escrita = $state(''), error = $state(''), pideLlave = $state(false);
  // La llave vive solo en memoria, para volver a entrar sin nadie enfrente. No se guarda: recargada, la pantalla depende de su galleta.
  let enMemoria: string | null = null;
  let fallos = 0, t: ReturnType<typeof setTimeout> | undefined;
  const tema = $derived(sesion.datos?.preferencias.tema ?? 'oro');

  async function entrar(k: string) {
    enMemoria = k; // audit F4: a network error keeps the key for the next try; only a real 401 forgets it
    try { await sesion.entrarPared(k); error = ''; pideLlave = false; fallos = 0; } catch (f) {
      if (f instanceof Falla && f.estado === 401) enMemoria = null; // revocada o mal escrita: no se martilla
      error = f instanceof Falla ? f.message : di('casa.algoFallo');
    }
  }
  /** Sin sesión: se prueba sola, cada vez más espaciado y sin pasar de un minuto. */
  async function probar() {
    t = undefined;
    if (sesion.estado === 'dentro') return;
    if (sesion.estado === 'fuera' && enMemoria) await entrar(enMemoria);
    else await sesion.mirar();
    programar();
  }
  function programar() {
    if (t || sesion.estado === 'dentro' || sesion.estado === 'mirando') return;
    t = setTimeout(() => void probar(), Math.min(60_000, 3000 * 1.6 ** fallos++));
  }
  $effect(() => { if (sesion.estado === 'dentro') fallos = 0; else untrack(programar); });

  onMount(() => {
    const k = new URLSearchParams(location.hash.slice(1)).get('llave');
    if (k) { history.replaceState(history.state, '', '/pared'); void entrar(k); }
    const v = setInterval(() => void updated.check().then((nueva) => { if (nueva) location.reload(); }).catch(() => {}), 36e5);
    return () => { clearInterval(v); clearTimeout(t); };
  });
</script>

{#if sesion.estado === 'dentro'}{#if sesion.rol !== 'pared'}<Pared />{:else}{#await conPanel()}<Pared />{:then m}<m.default />{:catch}<Pared />{/await}{/if}
{:else if sesion.estado !== 'mirando'}
  <main>
    <img src="/marca/sol-{tema}.svg" alt="" width="140" height="140" />
    {#if sesion.estado === 'sin_red'}<h1>{sesion.motivo || di('casa.tonatiuhContesta')}</h1><p class="tenue">{di('casa.reintentaSolaRedCasa')}</p>
    {:else if pideLlave}
      <h1>{di('casa.pantallaPared')}</h1>
      <form onsubmit={(e) => { e.preventDefault(); void entrar(escrita.trim()); escrita = ''; }}><label class="etiqueta">{di('casa.llaveEstaPantalla')} <input class="campo mono" type="password" bind:value={escrita} autocomplete="off" required /></label>{#if error}<p class="error-campo" role="alert">{error}</p>{/if}<button class="boton principal">{di('casa.encender')}</button></form>
    {:else}
      <h1>{di('casa.estaPantallaTieneAcceso')}</h1>
      {#if error}<p class="error-campo" role="alert">{error}</p>{/if}
      <p class="tenue">{di('casa.reintentaSolaVuelveCrea')}</p>
      <button class="boton plano" onclick={() => (pideLlave = true)}>{di('casa.escribirLlave')}</button>
    {/if}
  </main>
{/if}

<style>main { display: grid; place-content: center; justify-items: center; gap: 1.6rem; min-height: 100dvh; padding: 2rem; text-align: center; } form { display: grid; gap: 1rem; width: 20rem; max-width: 100%; text-align: left; }</style>
