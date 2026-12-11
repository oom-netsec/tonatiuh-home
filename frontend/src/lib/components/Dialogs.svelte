<script lang="ts">
  // The two dialogs every view shares: PIN and confirmation. The PIN is never stored: it is cleared on close.
  import { tr } from '#lib/language/language.svelte';
  import { Failure } from '#lib/api/client';
  import { ui } from '#lib/state/ui.svelte';
  import Dialog from './Dialog.svelte';
  import Icon from './Icon.svelte';

  let pin = $state(''), value = $state(''), understood = $state(false), error = $state(''), warning = $state<string | null>(null), inFlight = $state.raw<object | null>(null), confirming = $state.raw<object | null>(null);
  const p = $derived(ui.pin), busy = $derived(!!p && inFlight === p), block = $derived(busy ? null : (p?.block?.() ?? null));
  let written = $state('');
  $effect(() => { void ui.confirms; written = ''; });
  $effect(() => {
    value = p?.field?.value ?? '';
    warning = p?.warning ?? null;
    pin = error = '';
    understood = false;
  });

  async function accept(e: SubmitEvent) {
    e.preventDefault();
    const mine = p, own = () => ui.pin === mine; // it may have closed meanwhile, or another opened
    if (!mine || busy || block) return;
    if (warning && !understood) { error = tr('common.checkIUnderstandContinue'); return; }
    if (mine.field?.pattern && !mine.field.pattern.test(value)) { error = mine.field.help ?? tr('common.valueIsntValid'); return; }
    inFlight = mine;
    error = '';
    try {
      await mine.run(pin, understood, value);
      if (own()) ui.pin = null;
    } catch (f) {
      if (!own()) ui.failed(f);
      else if (f instanceof Failure && f.state === 428) { warning = f.message; error = tr('common.readWarningCheckContinue'); }
      else error = f instanceof Failure ? f.message : tr('common.somethingWentWrong');
    } finally {
      if (inFlight === mine) inFlight = null;
      if (own()) pin = '';
    }
  }

  async function confirm() {
    const c = ui.confirms;
    if (!c || confirming === c) return;
    confirming = c;
    try { await c.run(written); if (ui.confirms === c) ui.confirms = null; } catch (f) { if (ui.confirms === c) error = f instanceof Failure ? f.message : tr('common.somethingWentWrong'); else ui.failed(f); } finally { if (confirming === c) confirming = null; }
  }
</script>

<Dialog open={!!p} title={p?.title ?? ''} onClose={() => (ui.pin = null)}>
  <form onsubmit={accept}>
    <p class="dim">{p?.text}</p>
    {#if p?.field}
      <label class="label">{p.field.label}
        {#if p.field.type === 'list'}<select class="field" bind:value={value}>{#each p.field.options ?? [] as or (or)}<option>{or}</option>{/each}</select>
        {:else}<input class="field" bind:value={value} maxlength={p.field.max} />{/if}
        {#if p.field.help}<span>{p.field.help}</span>{/if}
      </label>
    {/if}
    {#if warning}
      <p class="dialog-warning">{warning}</p>
      <label class="checkbox"><input type="checkbox" bind:checked={understood} /> {tr('common.iUnderstandWhatGoes')}</label>
    {/if}
    <label class="label">{tr('common.pin')} <input class="field pin" type="password" inputmode="numeric" autocomplete="off" bind:value={pin} required /></label>
    {#if block}<p class="block row" role="status" id="bloqueo-pin"><Icon n="clock" t={18} /> {block}</p>{:else if error}<p class="field-error" role="alert">{error}</p>{/if}
    <div class="dialog-footer">
      <button type="button" class="button floorPlan" onclick={() => (ui.pin = null)}>{tr('common.cancel')}</button>
      <button class="button {p?.danger ? 'danger' : 'main'}" disabled={busy || !pin || !!block} aria-describedby={block ? 'pin-block' : undefined}>{busy ? tr('common.sending') : p?.button}</button>
    </div>
  </form>
</Dialog>

<Dialog open={!!ui.confirms} title={ui.confirms?.title ?? ''} onClose={() => { ui.confirms = null; error = ''; }}>
  <p class="dim">{ui.confirms?.text}</p>
  {#if ui.confirms?.write}<label class="label">{tr('common.typeContinue', { write: ui.confirms.write })} <input class="field" bind:value={written} autocomplete="off" spellcheck="false" /></label>{/if}
  {#if error}<p class="field-error" role="alert">{error}</p>{/if}
  <div class="dialog-footer">
    <button class="button floorPlan" onclick={() => (ui.confirms = null)}>{tr('common.cancel')}</button>
    <button class="button {ui.confirms?.danger ? 'danger' : 'main'}" disabled={(!!confirming && confirming === ui.confirms) || (!!ui.confirms?.write && written !== ui.confirms.write)} onclick={confirm}>{ui.confirms?.button}</button>
  </div>
</Dialog>

<Dialog open={!!ui.result} title={ui.result?.title ?? ''} onClose={() => (ui.result = null)} width="32rem">
  <ul class="result">{#each ui.result?.lines ?? [] as l, li (li)}<li><Icon n={l.ok ? 'ok' : 'warning'} t={18} /> {l.text}</li>{/each}</ul>
  <div class="dialog-footer"><button class="button main" onclick={() => (ui.result = null)}>{tr('common.close')}</button></div>
</Dialog>

<style>
  .result li { display: flex; align-items: center; gap: 0.8rem; padding: 0.7rem 0; border-bottom: 1px solid var(--edge); font-size: 1.05rem; }

  form { display: grid; gap: 1rem; }
  form p { margin: 0; }
  .dialog-warning { padding: 0.8rem 0 0.8rem 1rem; border-left: 2px solid var(--warning); color: var(--t1); }
  .block { color: var(--t1); }
  .pin { letter-spacing: 0.4em; font-family: var(--headings); font-size: 1.3rem; }
</style>
