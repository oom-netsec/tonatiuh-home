<script lang="ts">
  import { tr } from '#lib/language/language.svelte';
  import { Failure } from '#lib/api/client';
  import { session } from '#lib/state/session.svelte';
  let { theme }: { theme: 'gold' | 'ivory' } = $props();
  let user = $state(''), password = $state(''), error = $state(''), busy = $state(false);

  async function login(e: SubmitEvent) {
    e.preventDefault();
    if (busy) return;
    busy = true;
    error = '';
    try { await session.login(user.trim(), password); } catch (f) {
      error = f instanceof Failure ? (f.state === 429 ? tr('common.tooManyAttemptsWait') : f.message) : tr('common.somethingWentWrong');
    } finally { password = ''; busy = false; }
  }
</script>

<main>
  <div class="dawn" aria-hidden="true"></div>
  <section class="arrives">
    <img class="sun" src="/marca/sol-{theme}.svg" alt="" width="160" height="160" />
    <h1><img src="/marca/tonatiuh-word-{theme}.svg" alt={tr('common.tonatiuh')} /></h1>
    <hr class="horizon" />
    {#if session.state === 'no_network'}
      <p class="dim" role="alert">{tr('common.homeNetworkKeepsWorking', { reason: session.reason || tr('common.tonatiuhIsntResponding2') })}</p>
      <button class="button main" onclick={() => session.look()}>{tr('common.retry')}</button>
    {:else}
      <form onsubmit={login}>
        <label class="label">{tr('common.user')} <input class="field" bind:value={user} autocomplete="username" autocapitalize="none" spellcheck="false" required /></label>
        <label class="label">{tr('common.password2')} <input class="field" type="password" bind:value={password} autocomplete="current-password" required /></label>
        {#if error}<p class="field-error" role="alert">{error}</p>{/if}
        <button class="button main" disabled={busy}>{busy ? tr('common.signing') : tr('common.sign')}</button>
      </form>
    {/if}
  </section>
</main>

<style>
  main { position: relative; display: grid; place-items: center; min-height: 100dvh; padding: 2rem var(--margen); overflow: hidden; }
  .dawn { position: absolute; left: 50%; top: 50%; width: min(78rem, 180vw); aspect-ratio: 1.5; translate: -50% -66%; background: var(--halo) center / 100% 100% no-repeat; opacity: 0.55; pointer-events: none; }
  section { position: relative; display: grid; justify-items: center; gap: 1.6rem; width: min(22rem, 100%); text-align: center; }
  .sun { width: 9rem; height: 9rem; }
  h1 { width: 100%; } h1 img { display: block; width: 100%; }
  hr { width: 150%; }
  form { display: grid; gap: 1.1rem; width: 100%; text-align: left; }
  form .button { margin-top: 0.4rem; min-height: 3.1rem; }
</style>
