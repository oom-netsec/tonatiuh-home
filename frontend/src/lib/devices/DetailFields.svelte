<script lang="ts">
  // The detail fields when editing. Empty = not set.
  import { tr } from '#lib/language/language.svelte';
  import type { E } from '#lib/api/client';
  import { useDevices } from '#lib/state/readings';
  import Icon from '#lib/components/Icon.svelte';
  import { add, labelsOf, same } from './detail';
  interface F { serial: string; softwareOs: string; softwareVersion: string; purchase: string; warranty: string; labels: string[]; documents: E['Document'][] }
  let { f = $bindable() }: { f: F } = $props();
  const eq = useDevices(), id = $props.id();
  let fresh = $state(''), said = $state('');
  const suggested = $derived(labelsOf(eq.data ?? []).filter((x) => !f.labels.some((t) => same(t) === same(x.label))));
  function put() { const t = fresh.trim(), l = add(f.labels, t); if (l !== f.labels) { f.labels = l; said = tr('devices.setLabel', { label: t }); } fresh = ''; }
  function takes(t: string) { f.labels = f.labels.filter((x) => x !== t); said = tr('devices.removedLabel', { label: t }); }
  function moveByKey(e: KeyboardEvent) {
    if (e.isComposing) return;
    if ((e.key === 'Enter' || e.key === ',') && fresh.trim()) { e.preventDefault(); put(); }
    else if (e.key === 'Enter' || e.key === ',') e.preventDefault(); // so Enter doesn't save everything
    else if (e.key === 'Backspace' && !fresh && f.labels.length) takes(f.labels.at(-1)!);
  }
</script>

<fieldset>
  <legend>{tr('devices.record3')}</legend>
  <div class="fields">
    <label class="label">{tr('common.version')} <input class="field" bind:value={f.softwareVersion} maxlength="64" autocomplete="off" /></label>
    <label class="label">{tr('common.system')} <input class="field" bind:value={f.softwareOs} maxlength="64" autocomplete="off" /></label>
    <label class="label">{tr('common.serialNumber')} <input class="field mono" bind:value={f.serial} maxlength="64" autocomplete="off" spellcheck="false" /></label>
    <span></span>
    <label class="label">{tr('devices.purchaseDay')} <input class="field" type="date" bind:value={f.purchase} max={f.warranty || undefined} /></label>
    <label class="label">{tr('devices.warrantyUntil')} <input class="field" type="date" bind:value={f.warranty} min={f.purchase || undefined} /></label>
    <div class="width">
      <label class="label" for="{id}-e">{tr('devices.addTag')}</label>
      {#if f.labels.length}<ul class="row">{#each f.labels as t, ti (ti)}<li class="chip">{t}<button type="button" aria-label={tr('devices.removeLabel', { label: t })} onclick={() => takes(t)}><Icon n="close" t={14} /></button></li>{/each}</ul>{/if}
      <input class="field" id="{id}-e" bind:value={fresh} maxlength="24" list="{id}-l" autocomplete="off" aria-describedby="{id}-a" onkeydown={moveByKey} onblur={put} disabled={f.labels.length >= 12} />
      <datalist id="{id}-l">{#each suggested as x (x.label)}<option value={x.label}></option>{/each}</datalist>
      <p class="note" id="{id}-a">{tr('devices.enterCommaAddsUp')}</p>
      <span class="viewer-only" role="status">{said}</span>
    </div>
    <div class="width">
      <p class="label">{tr('devices.linksNotes')}</p>
      {#each f.documents as d, i (i)}<div class="doc">
        <label class="label">{tr('devices.title')} <input class="field" bind:value={d.title} maxlength="60" autocomplete="off" /></label>
        <label class="label">{tr('devices.what2')} <select class="field" bind:value={d.type}><option value="link">{tr('devices.link')}</option><option value="note">{tr('devices.note')}</option></select></label>
        <button type="button" class="button icon floorPlan" aria-label={tr('devices.removeDocument', { title: d.title || tr('devices.link') })} onclick={() => f.documents.splice(i, 1)}><Icon n="trash" t={18} /></button>
        <label class="label doc-value">{d.type === 'link' ? tr('devices.link') : tr('devices.note')} {#if d.type === 'link'}<input class="field" bind:value={d.value} maxlength="1000" inputmode="url" autocapitalize="none" spellcheck="false" />{:else}<textarea class="field" rows="2" bind:value={d.value} maxlength="1000"></textarea>{/if}</label>
      </div>{/each}
      <button type="button" class="button small" disabled={f.documents.length >= 10} onclick={() => f.documents.push({ title: '', type: 'link', value: '' })}><Icon n="more" t={16} /> {tr('devices.addLinkNote')}</button>
    </div>
  </div>
</fieldset>

<style>
  fieldset { margin: 0.6rem 0 1.2rem; padding: 1rem 0 0; border: 0; border-top: 1px solid var(--edge); } legend { float: left; width: 100%; font: 500 1.02rem var(--headings); margin-bottom: 0.8rem; } .fields { clear: both; display: grid; grid-template-columns: 1fr 1fr; gap: 1rem 1.4rem; } .width { grid-column: 1 / -1; min-width: 0; } .width > .label { margin: 0 0 0.4rem; }
  ul { gap: 0.4rem; margin-bottom: 0.5rem; } .chip { white-space: normal; } .chip button { display: grid; place-items: center; width: 1.75rem; height: 1.75rem; margin-right: -0.5rem; border: 0; background: none; color: inherit; cursor: pointer; } .note { margin: 0.4rem 0 0; font-size: 0.82rem; color: var(--t3); }
  .doc { display: grid; grid-template-columns: 1.6fr 1fr auto; align-items: end; gap: 0.6rem 0.8rem; margin-bottom: 1rem; padding-bottom: 1rem; border-bottom: 1px solid var(--edge); } .doc-value { grid-column: 1 / -1; }
  @media (max-width: 560px) { .fields { grid-template-columns: minmax(0, 1fr); } .fields > span { display: none; } .doc { grid-template-columns: 1fr auto; } .doc > .label:nth-child(2) { grid-column: 1; grid-row: 2; } }
</style>
