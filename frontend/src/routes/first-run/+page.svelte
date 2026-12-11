<script lang="ts" module>
  // Outside the component: changing language rebuilds the page and what was typed isn't lost.
  const NEW = { step: 0, code: '', token: '', user: '', password: '', password2: '', pin: '', pin2: '', speed: true, provider: '', home: '' };
  const w = $state({ ...NEW });
</script>

<script lang="ts">
  import { api, Failure, request, type E } from '#lib/api/client';
  import { tr, language, type Language } from '#lib/language/language.svelte';
  let status = $state<E['FirstRun'] | null>(null), error = $state(''), busy = $state(false), done = $state(false);
  request(api.GET('/first-run')).then((x) => (status = x), (f) => (error = f instanceof Failure ? f.message : tr('common.somethingWentWrong')));
  const fingerprint = $derived(status?.caFingerprint.match(/.{2}/g)?.join(':') ?? '');

  /** What each step checks before going on; a message if something is missing. */
  const checks: Record<number, () => string> = {
    2: () => (!/^[a-z0-9_.-]{3,30}$/.test(w.user) ? tr('firstRun.usernameTakes330') : w.password.length < 12 ? tr('firstRun.passwordNeedsLeast12') : w.password !== w.password2 ? tr('firstRun.theyDontMatch') : ''),
    3: () => (!/^[0-9]{6,8}$/.test(w.pin) ? tr('firstRun.pinHas68') : w.pin !== w.pin2 ? tr('firstRun.theyDontMatch') : ''),
  };

  async function follow(e: SubmitEvent) {
    e.preventDefault();
    if (busy) return;
    error = checks[w.step]?.() ?? '';
    if (error) return;
    busy = true;
    try {
      if (w.step === 0) {
        if (!/^[A-Za-z0-9]{8}$/.test(w.code.trim())) { error = tr('firstRun.codeHas8Letters'); return; }
        w.token = (await request(api.POST('/first-run/claim', { body: { code: w.code.trim() } }))).token;
      } else if (w.step === 5) {
        const optional = (k: 'provider' | 'home') => (w[k].trim() ? { [k]: w[k].trim() } : {});
        await request(api.POST('/first-run/finish', { body: { token: w.token, language: language.current, admin: { user: w.user, password: w.password }, pin: w.pin, speed: w.speed, ...optional('provider'), ...optional('home') } }));
        Object.assign(w, NEW); // neither the password nor the PIN stays in memory
        done = true;
        return;
      }
      w.step++;
    } catch (f) {
      error = f instanceof Failure ? f.message : tr('common.somethingWentWrong');
      if (f instanceof Failure && f.code === 'token') w.step = 0; // expired: back to the code
    } finally { busy = false; }
  }
  const behind = () => { error = ''; w.step--; };
  const otherLanguage = (i: Language) => void language.change(i).catch(() => {});
</script>

<main>
  <div class="dawn" aria-hidden="true"></div>
  <section>
    <img class="sun" src="/brand/sol-gold.svg" alt="" width="120" height="120" />
    {#if done || (status && !status.pending)}
      <h1>{tr('firstRun.tonatiuhReady')}</h1>
      {#if done}
        <div class="fingerprint"><h2>{tr('firstRun.certificateFingerprint')}</h2><code>{fingerprint}</code><p class="dim">{tr('firstRun.firstTimeBrowserWill')}</p></div>
      {:else}<p class="dim">{tr('firstRun.firstStartAlreadyDone')}</p>{/if}
      <a class="button main" href="/">{tr('common.sign')}</a>
    {:else}
      <h1>{tr('firstRun.firstStart')}</h1>
      {#if status}
        <p class="dim">{tr('firstRun.step', { n: w.step + 1 })}</p>
        <form onsubmit={follow}>
          {#if w.step === 0}
            <label class="label">{tr('firstRun.oneTimeCode')} <input class="field mono" bind:value={w.code} maxlength="8" autocomplete="one-time-code" autocapitalize="characters" spellcheck="false" required /></label>
            <p class="dim">{tr('firstRun.installerPrintedTonatiuhStatus')}</p>
          {:else if w.step === 1}
            <fieldset><legend class="label">{tr('firstRun.language')}</legend>
              {#each [['es', tr('firstRun.espaOl')], ['en', tr('firstRun.english')]] as const as [i, name] (i)}<label class="option"><input type="radio" name="idioma" value={i} checked={language.current === i} onchange={() => otherLanguage(i)} /> {name}</label>{/each}
            </fieldset>
          {:else if w.step === 2}
            <p>{tr('firstRun.administratorAccount')}</p>
            <label class="label">{tr('common.user')} <input class="field" bind:value={w.user} autocomplete="username" autocapitalize="none" spellcheck="false" required /></label>
            <label class="label">{tr('common.password2')} <input class="field" type="password" bind:value={w.password} autocomplete="new-password" required /></label>
            <label class="label">{tr('firstRun.repeatPassword')} <input class="field" type="password" bind:value={w.password2} autocomplete="new-password" required /></label>
          {:else if w.step === 3}
            <label class="label">{tr('firstRun.pin')} <input class="field mono" type="password" inputmode="numeric" bind:value={w.pin} autocomplete="off" required /></label>
            <label class="label">{tr('firstRun.repeatPin')} <input class="field mono" type="password" inputmode="numeric" bind:value={w.pin2} autocomplete="off" required /></label>
            <p class="dim">{tr('firstRun.askedEverythingChangesSomething')}</p>
          {:else if w.step === 4}
            <label class="option"><input type="checkbox" bind:checked={w.speed} /> {tr('firstRun.measureInternetSpeed')}</label>
            <p class="dim">{tr('firstRun.measureTonatiuhConnectsSpeed')}</p>
          {:else}
            <p class="dim">{tr('firstRun.optional')}</p>
            <label class="label">{tr('firstRun.internetProvider')} <input class="field" bind:value={w.provider} maxlength="60" /></label>
            <p class="dim">{tr('firstRun.wantSeeProviderReport')}</p>
            <label class="label">{tr('firstRun.nameHouse')} <input class="field" bind:value={w.home} maxlength="60" /></label>
          {/if}
          {#if error}<p class="field-error" role="alert">{error}</p>{/if}
          <div class="buttons">
            {#if w.step > 1}<button type="button" class="button" onclick={behind}>{tr('firstRun.back')}</button>{/if}
            <button class="button main" disabled={busy}>{w.step === 5 ? tr('firstRun.finish') : tr('firstRun.next')}</button>
          </div>
        </form>
      {:else if error}<p class="field-error" role="alert">{error}</p>{/if}
    {/if}
  </section>
</main>

<style>
  main { position: relative; display: grid; place-items: center; min-height: 100dvh; padding: 2rem var(--gutter); overflow: hidden; }
  .dawn { position: absolute; left: 50%; top: 50%; width: min(78rem, 180vw); aspect-ratio: 1.5; translate: -50% -66%; background: var(--halo) center / 100% 100% no-repeat; opacity: 0.55; pointer-events: none; }
  section { position: relative; display: grid; justify-items: center; gap: 1.2rem; width: min(26rem, 100%); text-align: center; }
  .sun { width: 6rem; height: 6rem; }
  form { display: grid; gap: 1.1rem; width: 100%; text-align: left; }
  fieldset { display: grid; gap: 0.6rem; margin: 0; padding: 0; border: 0; }
  .option { display: flex; gap: 0.6rem; align-items: center; min-height: 2.75rem; }
  .buttons { display: flex; justify-content: flex-end; gap: 0.8rem; margin-top: 0.4rem; } .buttons .button { min-height: 3.1rem; }
  .fingerprint { display: grid; gap: 0.6rem; width: 100%; } code { overflow-wrap: anywhere; font-size: 0.95rem; }
</style>
