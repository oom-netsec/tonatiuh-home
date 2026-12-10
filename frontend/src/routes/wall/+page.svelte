<script lang="ts">
  // Pantalla de pared: sin botones, siempre en Base. La llave llega en el fragmento (#llave=…), que nunca viaja al servidor en la dirección.
  import { tr } from '#lib/language/language.svelte';
  import { onMount, untrack } from 'svelte';
  import { updated } from '$app/state';
  import { Failure } from '#lib/api/client';
  import { session } from '#lib/state/session.svelte';
  import Wall from '#lib/home/Wall.svelte';
  import { language } from '#lib/language/language.svelte';
  // El panel trae los textos de todas las secciones: solo se baja si es una pared, y con ellos.
  const withPanel = () => language.fetch('rest').then(() => import('#lib/panels/WallPanel.svelte'));
  let written = $state(''), error = $state(''), keyAsks = $state(false);
  // La llave vive solo en memoria, para volver a entrar sin nadie enfrente. No se guarda: recargada, la pantalla depende de su galleta.
  let inMemory: string | null = null;
  let failures = 0, t: ReturnType<typeof setTimeout> | undefined;
  const theme = $derived(session.data?.preferences.theme ?? 'gold');

  async function login(k: string) {
    inMemory = k; // audit F4: a network error keeps the key for the next try; only a real 401 forgets it
    try { await session.wallLogin(k); error = ''; keyAsks = false; failures = 0; } catch (f) {
      if (f instanceof Failure && f.state === 401) inMemory = null; // revocada o mal escrita: no se martilla
      error = f instanceof Failure ? f.message : tr('home.somethingWentWrong');
    }
  }
  /** Sin sesión: se prueba sola, cada vez más espaciado y sin pasar de un minuto. */
  async function test() {
    t = undefined;
    if (session.state === 'inside') return;
    if (session.state === 'away' && inMemory) await login(inMemory);
    else await session.look();
    scheduleChange();
  }
  function scheduleChange() {
    if (t || session.state === 'inside' || session.state === 'checking') return;
    t = setTimeout(() => void test(), Math.min(60_000, 3000 * 1.6 ** failures++));
  }
  $effect(() => { if (session.state === 'inside') failures = 0; else untrack(scheduleChange); });

  onMount(() => {
    const h = new URLSearchParams(location.hash.slice(1)), k = h.get('key') ?? h.get('llave'); // walls paired under 0.3 carry #llave=
    if (k) { history.replaceState(history.state, '', '/wall'); void login(k); }
    const v = setInterval(() => void updated.check().then((fresh) => { if (fresh) location.reload(); }).catch(() => {}), 36e5);
    return () => { clearInterval(v); clearTimeout(t); };
  });
</script>

{#if session.state === 'inside'}{#if session.role !== 'wall'}<Wall />{:else}{#await withPanel()}<Wall />{:then m}<m.default />{:catch}<Wall />{/await}{/if}
{:else if session.state !== 'checking'}
  <main>
    <img src="/marca/sol-{theme}.svg" alt="" width="140" height="140" />
    {#if session.state === 'no_network'}<h1>{session.reason || tr('home.tonatiuhIsntResponding')}</h1><p class="dim">{tr('home.retriesOwnHomeNetwork')}</p>
    {:else if keyAsks}
      <h1>{tr('home.wallDisplay')}</h1>
      <form onsubmit={(e) => { e.preventDefault(); void login(written.trim()); written = ''; }}><label class="label">{tr('home.keyDisplay')} <input class="field mono" type="password" bind:value={written} autocomplete="off" required /></label>{#if error}<p class="field-error" role="alert">{error}</p>{/if}<button class="button main">{tr('home.turn')}</button></form>
    {:else}
      <h1>{tr('home.displayDoesntHaveAccess')}</h1>
      {#if error}<p class="field-error" role="alert">{error}</p>{/if}
      <p class="dim">{tr('home.retriesOwnDoesntCome')}</p>
      <button class="button floorPlan" onclick={() => (keyAsks = true)}>{tr('home.enterKey')}</button>
    {/if}
  </main>
{/if}

<style>main { display: grid; place-content: center; justify-items: center; gap: 1.6rem; min-height: 100dvh; padding: 2rem; text-align: center; } form { display: grid; gap: 1rem; width: 20rem; max-width: 100%; text-align: left; }</style>
