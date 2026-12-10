<script lang="ts">
  // El orden de los paneles y cuál abre al entrar: se guardan juntos.
  import { tr } from '#lib/language/language.svelte';
  import { api, Failure, request, type E } from '#lib/api/client';
  import Icon from '#lib/components/Icon.svelte';
  let { d, onSave, onClose }: { d: E['Panels']; onSave: () => Promise<void>; onClose: () => void } = $props();
  // svelte-ignore state_referenced_locally (se monta al abrir)
  let l = $state.raw(d.panels.map((p) => ({ id: p.id, name: p.name }))), opens = $state<string>(d.opens ?? ''), error = $state(''), said = $state('');
  function up(i: number, n: number) { const j = i + n; if (j < 0 || j >= l.length) return; const x = [...l]; [x[i], x[j]] = [x[j]!, x[i]!]; l = x; said = tr('panels.inRemained', { name: x[j]!.name, location: j + 1, from: x.length }); }
  async function saves(ev: SubmitEvent) {
    ev.preventDefault();
    try { await request(api.PUT('/panels/order', { body: { order: l.map((p) => p.id), opens: opens || null } })); await onSave(); onClose(); } catch (f) { error = f instanceof Failure ? f.message : tr('common.somethingWentWrong'); }
  }
</script>

<form onsubmit={saves}>
  <fieldset><legend>{tr('panels.whichOneOpensFirst')}</legend><label class="checkbox"><input type="radio" bind:group={opens} value="" /> {tr('common.home')}</label>
    <ol>{#each l as p, i (p.id)}<li><label class="checkbox grows"><input type="radio" bind:group={opens} value={p.id} /> {p.name}</label><button type="button" class="button small icon floorPlan" disabled={!i} aria-label={tr('panels.moveEarlier', { name: p.name })} onclick={() => up(i, -1)}><Icon n="chevronUp" t={16} /></button><button type="button" class="button small icon floorPlan" disabled={i === l.length - 1} aria-label={tr('panels.moveLater', { name: p.name })} onclick={() => up(i, 1)}><Icon n="chevronDown" t={16} /></button></li>{/each}</ol></fieldset>
  <p class="viewer-only" role="status">{said}</p>
  {#if error}<p class="field-error" role="alert">{error}</p>{/if}
  <div class="dialog-footer"><button type="button" class="button floorPlan" onclick={onClose}>{tr('common.cancel')}</button><button class="button main">{tr('panels.save')}</button></div>
</form>

<style>fieldset { margin: 0; padding: 0; border: 0; } legend { color: var(--t2); font-size: 0.85rem; } ol { margin: 0; padding: 0; list-style: none; } li { display: flex; align-items: center; gap: 0.3rem; border-bottom: 1px solid var(--filo); }</style>
