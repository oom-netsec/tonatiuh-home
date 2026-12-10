<script lang="ts" module>
  import { tr as di_ } from '#lib/language/language.svelte';
  import { api as api_, request as request_, type E as E_ } from '#lib/api/client';
  import { progress as progress_ } from '#lib/state/progress.svelte';
  import { ui as ui_ } from '#lib/state/ui.svelte';
  /** Desbloquear lo puesto a mano: confirmación con nombre y MAC, y PIN. */
  export const unblock = (b: E_['WifiBlock'], onFail: () => void) => (ui_.pin = {
    title: di_('network.unblockA', { name: b.name ?? b.mac }), text: `${di_('network.willAbleJoinWi', { mac: b.mac })}${b.who ? '' : ` ${di_('network.tonatiuhDidNotSet')}`}`, button: di_('network.unblock'),
    run: async (pin) => { try { progress_.arrives(await request_(api_.POST('/network/wifi/blocks', { params: { header: { 'X-Pin': pin } }, body: { action: 'unblock', mac: b.mac, name: b.name, confirmed: true } }))); } catch (f) { onFail(); throw f; } },
  });
</script>

<script lang="ts">
  // A quién no deja entrar el controlador, leído de él. Nulo es «no se sabe», nunca «ninguno».
  import { tr } from '#lib/language/language.svelte';
  import { untrack } from 'svelte';
  import type { E } from '#lib/api/client';
  import { progress } from '#lib/state/progress.svelte';
  import type { Resource } from '#lib/state/resource.svelte';
  import { session } from '#lib/state/session.svelte';
  import { ago, hour, byLanguage } from '#lib/format';
  import Load from '#lib/components/Load.svelte';
  import Icon from '#lib/components/Icon.svelte';
  let { r }: { r: Resource<E['WifiBlocks']> } = $props();
  type B = E['WifiBlock'];
  // Quien entra a media: el cambio ya viene en la lista.
  $effect(() => { const c = r.data?.inProgress; if (c) untrack(() => progress.arrives(c)); });
  const or = byLanguage((l) => new Intl.ListFormat(l, { type: 'conjunction' }));
  const MISSING: Record<E['WifiBlocks']['missing'][number], () => string> = { address: () => tr('network.missing_address'), user: () => tr('network.missing_user'), key: () => tr('network.missing_key'), fingerprint: () => tr('network.missing_fingerprint'), untouchables: () => tr('network.missing_untouchables') };
  const TYPE: Record<B['type'], () => string> = { manual: () => tr('network.setHandController'), from_controller: () => tr('network.controllerExcludedOwn'), unknown: () => tr('network.notKnownWhyExcluded') };
  const who = (b: B) => (b.type === 'manual' && b.who ? tr('network.blocked3', { who: b.who, ago: ago(b.since) }) : (TYPE[b.type] ?? TYPE.unknown)());
  const limit = (p: E['WifiBlocks']['perHour']) => (p.remain === null ? tr('network.notKnownHowMany') : p.remain ? tr('network.blocksLeftHour', { remain: p.remain, max: p.max }) : p.free ? tr('network.allBlocksHourUsed', { max: p.max, free: hour(p.free) }) : tr('network.allBlocksHourUsed2', { max: p.max }));
  const loose = (b: B) => unblock(b, () => void r.load());
</script>

<section aria-labelledby="bloqueados">
  <div class="head"><h2 id="bloqueados">{tr('network.blocked')}</h2><p>{tr('network.whatWiFiController')}</p></div>
  <Load {r} shape="lines" rows={3}>
    {#snippet children(d)}
      {#if d.state !== 'ready'}
        <div class="state" class:height={d.state === 'fingerprint'} role="status"><Icon n={d.state === 'not_configured' ? 'info' : 'warning'} t={20} /><div>{#if d.state === 'fingerprint'}<b>{tr('network.notKnownController')}</b>{/if}<p>{d.reason}</p>{#if d.missing.length}<p class="dim">{tr('network.missingServer', { list: or().format(d.missing.map((f) => (Object.hasOwn(MISSING, f) ? MISSING[f]() : f))) })}</p>{/if}</div></div>
      {/if}
      {#if d.state !== 'not_configured'}
        <p class="dim row">{d.read ? tr('network.readAgo', { ago: ago(d.read) }) : ''} {limit(d.perHour)} <button class="button small floorPlan" disabled={r.loading} onclick={() => void r.load()}>{tr('network.readAgain')}</button></p>
        {#if !d.blocked}<p class="note"><Icon n="unknown" t={16} /> {tr('network.notKnownWhoBlocked')}</p>
        {:else if !d.blocked.length}<p class="empty">{tr('network.nobodyBlocked')}</p>
        {:else}<ul class="list">{#each d.blocked as b (b.mac)}
          <li><div class="grows"><b>{#if b.device}<a href="/devices/{b.device}">{b.name ?? b.mac}</a>{:else}<a href="/network/record/{b.mac}">{b.name ?? tr('network.unidentifiedDevice')}</a>{/if}</b> <span class="mono">{b.mac}</span>
            <p class="dim">{who(b)}{b.reason ? `. ${b.reason}` : ''}</p>
            {#if !b.who && b.brand}<p class="dim-very">{tr('network.controllerSays', { brand: b.brand })}</p>{/if}
            {#if b.privateMac}<p class="dim-very">{tr('network.macPrivateMayChange').trim()}</p>{/if}
            {#if !b.can && b.whyNot}<p class="note"><Icon n="lock" t={16} /> {b.whyNot}</p>{/if}</div>
            {#if b.can && session.can('changeWifiBlock')}<button class="button small" disabled={d.state !== 'ready'} onclick={() => loose(b)}>{tr('network.unblock')}<span class="viewer-only">: {b.name ?? b.mac}</span></button>{/if}</li>
        {/each}</ul>{/if}
        <ul class="notices-b">{#each d.notices as a, i (i)}<li><Icon n="info" t={16} /> {a}</li>{/each}</ul>
        <details class="collapsible"><summary>{tr('network.untouchable')}</summary>
          <p class="dim">{d.untouchables ? tr('network.theyNeverBlockedList') : tr('network.listMissingUnusableNobody')}</p>
          <ul class="list">{#each d.untouchables ?? [] as i (i.mac)}<li><div class="grows"><b>{i.name}</b> <span class="mono">{i.mac}</span>{#if i.why}<p class="dim">{i.why}</p>{/if}</div></li>{/each}</ul>
        </details>
      {/if}
    {/snippet}
  </Load>
</section>

<style>
  section { margin-top: 3.4rem; max-width: 62rem; } .list li { display: flex; flex-wrap: wrap; align-items: center; gap: 0.6rem 1.4rem; padding: 0.9rem 0; border-bottom: 1px solid var(--filo); } .list .grows { min-width: min(100%, 16rem); } .list p { margin: 0.15rem 0 0; } .list b { font-weight: 500; } .mono { color: var(--t2); font-size: 0.88rem; overflow-wrap: anywhere; }
  .state { display: grid; grid-template-columns: auto 1fr; gap: 0.9rem; padding: 1rem 0 1rem 1rem; margin-bottom: 1rem; border-left: 2px solid var(--filo-fuerte); } .state p { margin: 0; } .height { border-color: var(--caido); } .height > :global(svg) { color: var(--caido); } .notices-b { display: grid; gap: 0.35rem; margin: 1.2rem 0; color: var(--t2); font-size: 0.88rem; } .notices-b li { display: flex; align-items: baseline; gap: 0.6rem; } .notices-b :global(svg) { flex: none; translate: 0 0.15em; }
</style>
