<script lang="ts">
  // El agente de una PC o servidor. Solo para quien administra. La contraseña nueva vive solo aquí, mientras se ve:
  // ni en el estado compartido, ni en la dirección, ni en el historial; al cerrarla o salir, se pierde.
  import { tr } from '#lib/language/language.svelte';
  import { untrack } from 'svelte';
  import { api, Failure, request, type E } from '#lib/api/client';
  import { use } from '#lib/state/resource.svelte';
  import { ui } from '#lib/state/ui.svelte';
  import { date, ago } from '#lib/format';
  import Load from '#lib/components/Load.svelte';
  import Copy from '#lib/components/Copy.svelte';
  import Icon from '#lib/components/Icon.svelte';
  let { e }: { e: E['Device'] } = $props();
  const path = untrack(() => ({ device: e.id }));
  /** 404 = no tiene agente: es un estado, no un error. */
  const r = use(`agente:${path.device}`, async () => { try { return { a: await request(api.GET('/devices/{device}/agent', { params: { path } })) }; } catch (f) { if (f instanceof Failure && f.state === 404) return { a: null }; throw f; } }, 'inventory');
  let a = $state.raw<E['NewAgent'] | null>(null);
  const noAgent = $derived(e.type === 'server' ? tr('devices.serverHasNoAgent') : tr('devices.computerHasNoAgent'));
  function enroll() {
    ui.pin = { title: tr('devices.titleEnrollAgent', { name: e.name }), text: tr('devices.userCreatedHomeBroker'), button: tr('devices.add'),
      run: async (pin) => { a = await request(api.POST('/devices/{device}/agent', { params: { path, header: { 'X-Pin': pin } } })); await r.load(); } };
  }
  function rotate() {
    ui.pin = { title: tr('devices.rotatePassword'), text: tr('devices.newPasswordIssuedWhich'), button: tr('devices.rotate'), warning: tr('devices.doingRestartsHomeBroker'),
      run: async (pin) => { a = await request(api.POST('/devices/{device}/agent/rotate', { params: { path, header: { 'X-Pin': pin } } })); await r.load(); } };
  }
  function revoke() {
    ui.pin = { title: tr('devices.revokeAgent'), text: tr('devices.userStopsCountingRight'), button: tr('devices.revoke'), danger: true, warning: tr('devices.doingRestartsHomeBroker'),
      run: async (pin) => { await request(api.DELETE('/devices/{device}/agent', { params: { path, header: { 'X-Pin': pin } } })); a = null; await r.load(); } }; // 202: sigue «revocado» hasta que el broker lo acuse
  }
  const example = (x: { user: string; topic: string }) => tr('devices.serverTonatiuhLocalCa', { port: a?.port ?? 8883, user: x.user, theme: x.topic });
</script>

<section aria-labelledby="agente-h">
  <div class="head"><h2 id="agente-h">{tr('devices.agent')}</h2></div>
  <p class="dim">{tr('devices.programDevicePublishesStatus')}</p>
  {#if a}
    <fieldset class="a-time">
      <legend>{tr('devices.agentPassword')}</legend>
      <p class="warning-t warning"><Icon n="warning" t={16} /> <span>{tr('devices.copyNowWillNot')}</span></p>
      {#if a.broker === 'pending'}<p class="dim">{tr('devices.brokerDoesNotHave')}</p>{/if}
      <div class="row"><Copy text={a.password} name={tr('devices.agentPassword')} /><button class="button small" onclick={() => (a = null)}>{tr('devices.iSaved')}</button></div>
    </fieldset>
  {/if}
  <Load {r} rows={2}>
    {#snippet children({ a })}
      {#if !a}
        <p>{noAgent}</p>
        {#if e.stage !== 'retired'}<button class="button" onclick={enroll}><Icon n="more" t={18} /> {tr('devices.addAgent')}</button>{/if}
      {:else if a.revoked}
        <p class="warning-t warning"><Icon n="clock" t={16} /> <span>{tr('devices.revokedBrokerHasNot', { when: date(a.revoked) })}</span></p>
        <button class="button small" disabled={r.loading} onclick={r.load}>{tr('devices.askAgain')}</button>
      {:else}
        <dl class="data">
          <div><dt>{tr('devices.user3')}</dt><dd class="mono">{a.user}</dd></div>
          <div><dt>{tr('devices.topic')}</dt><dd class="mono">{a.topic}</dd></div>
          <div><dt>{tr('devices.added')}</dt><dd>{date(a.created)}</dd></div>
          {#if a.rotated}<div><dt>{tr('devices.passwordRotated')}</dt><dd>{date(a.rotated)}</dd></div>{/if}
        </dl>
        {#if a.broker === 'applied'}<p class="t-ok warning"><Icon n="ok" t={16} /> <span>{tr('devices.broker')}</span></p>
        {:else}<p class="warning-t warning"><Icon n="clock" t={16} /> <span>{tr('devices.pendingBrokerServerHas')}</span></p><button class="button small" disabled={r.loading} onclick={r.load}>{tr('devices.askAgain')}</button>{/if}
        <p>{a.last ? tr('devices.lastMessage', { ago: ago(a.last) }) : tr('devices.hasNotPublishedYet')}</p>
        {#if a.dropped}<p class="warning-t">{tr('devices.messagesDiscardedOver16', { n: a.dropped })}</p>{/if}
        <div class="row"><button class="button small" onclick={rotate}>{tr('devices.rotatePassword')}</button><button class="button small floorPlan" onclick={revoke}>{tr('devices.revokeAgent')}</button></div>
        <figure aria-labelledby="agente-ej">
          <figcaption id="agente-ej">{tr('devices.exampleConfiguration')}</figcaption>
          <Copy text={example(a)} name={tr('devices.exampleConfiguration')} />
        </figure>
      {/if}
    {/snippet}
  </Load>
</section>

<style>
  .head h2 { margin: 0; } section > p { margin: 0.4rem 0 0.9rem; }
  .a-time { margin: 0 0 1.2rem; padding: 1rem 1.1rem; border: 1px solid var(--metal); border-radius: var(--corte); min-width: 0; }
  legend { padding: 0 0.4rem; font: 400 1.05rem var(--titulos); }
  .warning { display: flex; gap: 0.45rem; align-items: flex-start; margin: 0.4rem 0 0.8rem; }
  .row { display: flex; flex-wrap: wrap; gap: 0.5rem; align-items: center; margin: 0.6rem 0; }
  .data div { display: grid; grid-template-columns: 9rem 1fr; gap: 0.6rem; padding: 0.4rem 0; } dt { color: var(--t2); } dd { margin: 0; overflow-wrap: anywhere; }
  figure { margin: 1.2rem 0 0; } figcaption { color: var(--t2); font-size: 0.9rem; }
  @media (max-width: 520px) { .data div { grid-template-columns: 1fr; gap: 0.1rem; } }
</style>
