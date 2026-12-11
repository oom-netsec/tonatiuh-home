<script lang="ts">
  // Block a MAC on the Wi-Fi: who, what it won't reach, why, and PIN. The core says what is possible on open.
  import { tr } from '#lib/language/language.svelte';
  import { onMount, untrack } from 'svelte';
  import { api, Failure, request, type E } from '#lib/api/client';
  import { progress } from '#lib/state/progress.svelte';
  import { live } from '#lib/state/live.svelte';
  import Dialog from '#lib/components/Dialog.svelte';
  import Skeleton from '#lib/components/Skeleton.svelte';
  import Icon from '#lib/components/Icon.svelte';
  let props: { mac: string; onClose: () => void } = $props();
  const mac = untrack(() => props.mac), STRONG = ['block.warning.rotating_mac', 'block.warning.unreachable', 'block.warning.since'], GENERAL = ['block.warning.restart', 'block.warning.scope'];
  let x = $state.raw<E['CanBlock'] | null>(null), reason = $state(''), written = $state(''), understood = $state(false), pin = $state(''), error = $state(''), busy = $state(false);
  const end = mac.slice(-5), clean = (t: string) => t.trim().toLocaleLowerCase();
  const confirms = $derived(!!x && (x.name ? clean(written) === clean(x.name) : clean(written).replaceAll(/[:-]/g, '') === end.replace(':', '')));
  let onlyCisco = $state(false); // 1.19: the controller no longer sees it (it is on the TP-Link): retrying won't help
  const ready = $derived(confirms && understood && !!reason.trim() && !!pin && !busy && !onlyCisco);
  const where = (p: E['CanBlock']) => (!p.via || p.entersVia === 'unknown' ? tr('network.notKnownHowConnects') : tr(p.entersVia === 'cable' ? 'network.connectedCable' : p.entersVia === 'other_router' ? 'network.connectedThroughAnotherRouter' : 'network.connectedThrough', { via: p.via }));
  const key = (p: E['CanBlock'], i: number) => (p.texts as Record<string, { key: string }> | undefined)?.[`notices.${i}`]?.key ?? '';
  const strong = (p: E['CanBlock'], i: number) => STRONG.includes(key(p, i));
  // The general ones always go, even if this MAC's arrive empty.
  const own = (p: E['CanBlock']) => p.notices.flatMap((a, i) => (GENERAL.includes(key(p, i)) ? [] : [{ a, strong: strong(p, i) }]));
  const looks = async () => { try { x = await request(api.GET('/network/wifi/blocks/{mac}', { params: { path: { mac } } })); error = ''; } catch (f) { error = f instanceof Failure ? f.message : tr('common.somethingWentWrong'); } };
  onMount(() => void looks());
  // If the controller was slow, the list arrives later and says so.
  $effect(() => live.al('inventory', (d) => { if (d.object === 'blocks' && !x) void looks(); }));

  async function sends(e: SubmitEvent) {
    e.preventDefault();
    if (!x || !ready) return;
    busy = true;
    error = '';
    try {
      progress.arrives(await request(api.POST('/network/wifi/blocks', { params: { header: { 'X-Pin': pin } }, body: { action: 'block', mac, name: x.name, reason: reason.trim(), confirmed: true } })));
      props.onClose();
    } catch (f) {
      const m = f instanceof Failure ? f.message : tr('common.somethingWentWrong');
      if (f instanceof Failure && f.code === 'name') { // it is someone else now: confirm again
        written = '';
        understood = false;
        x = null;
        await looks();
        error = x ? tr('network.otherAlreadyIs', { message: m, name: (x as E['CanBlock']).name ?? mac }) : m;
      } else { error = m; if (f instanceof Failure && f.key === 'error.block.cisco_only') onlyCisco = true; }
    } finally { busy = false; pin = ''; }
  }
</script>

<Dialog open title={tr('network.blockWiFi2', { name: x?.name ?? tr('network.unidentifiedDevice') })} onClose={props.onClose} width="34rem">
  {#if !x}{#if error}<p class="field-error" role="alert">{error}</p>{:else}<Skeleton shape="lines" rows={3} />{/if}
    <div class="dialog-footer"><button class="button" onclick={props.onClose}>{tr('common.close')}</button></div>
  {:else}
    <p class="mac mono">{mac}</p>
    <p class="dim">{where(x)}</p>
    {#if !x.can}<p class="note" role="status"><Icon n="lock" t={18} /> {x.whyNot}</p>
    {:else}
      <form onsubmit={sends}>
        <p>{tr('network.controllerAskedDropCant')}</p>
        <ul><li><Icon n="info" t={18} /> <span>{tr('network.neverSavedControllerRestarts')}</span></li><li><Icon n="info" t={18} /> <span>{tr('network.onlyReachesControllerAps')}</span></li>{#each own(x) as y, i (i)}<li class:strong={y.strong}><Icon n={y.strong ? 'warning' : 'info'} t={18} /> <span>{y.a}</span></li>{/each}</ul>
        <label class="checkbox"><input type="checkbox" bind:checked={understood} required /> {tr('network.iReadIUnderstand')}</label>
        <label class="label">{tr('network.reason')} <input class="field" bind:value={reason} maxlength="100" required autocomplete="off" /><span>{tr('network.up100CharactersStays')}</span></label>
        <label class="label">{x.name ? tr('network.typeConfirm', { name: x.name }) : tr('network.typeLast4Mac', { mac: end })} <input class="field" bind:value={written} required autocomplete="off" autocapitalize="none" spellcheck="false" /></label>
        <label class="label">{tr('common.pin')} <input class="field pin" type="password" inputmode="numeric" autocomplete="off" bind:value={pin} required /></label>
        {#if error}<p class="field-error" role="alert">{error}</p>{/if}
        <div class="dialog-footer"><button type="button" class="button floorPlan" onclick={props.onClose}>{tr('common.cancel')}</button><button class="button danger" disabled={!ready}>{busy ? tr('common.sending') : tr('network.block2')}</button></div>
      </form>
    {/if}
    {#if !x.can}<div class="dialog-footer"><button class="button main" onclick={props.onClose}>{tr('common.close')}</button></div>{/if}
  {/if}
</Dialog>

<style>
  form { display: grid; gap: 1rem; } form p, .mac, .dim { margin: 0; } .mac { font-size: 1.25rem; overflow-wrap: anywhere; } .dim { margin-bottom: 1rem; } .pin { letter-spacing: 0.4em; font-family: var(--headings); font-size: 1.3rem; }
  ul { display: grid; gap: 0.6rem; } li { display: grid; grid-template-columns: auto 1fr; gap: 0.7rem; color: var(--t2); } .strong { padding: 0.6rem 0 0.6rem 0.8rem; border-left: 2px solid var(--warning); color: var(--t1); } .strong :global(svg) { color: var(--warning); }
</style>
