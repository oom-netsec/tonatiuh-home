<script lang="ts">
  // El agente de una PC o servidor (contrato 1.14). Solo para quien administra. La contraseña nueva vive solo aquí, mientras se ve:
  // ni en el estado compartido, ni en la dirección, ni en el historial; al cerrarla o salir, se pierde.
  import { di } from '#lib/idioma/idioma.svelte';
  import { untrack } from 'svelte';
  import { api, Falla, pedir, type E } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  import { ui } from '#lib/estado/ui.svelte';
  import { fecha, hace } from '#lib/formato';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Copiar from '#lib/componentes/Copiar.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  let { e }: { e: E['Equipo'] } = $props();
  const path = untrack(() => ({ equipo: e.id }));
  /** 404 = no tiene agente: es un estado, no un error. */
  const r = usar(`agente:${path.equipo}`, async () => { try { return { a: await pedir(api.GET('/equipos/{equipo}/agente', { params: { path } })) }; } catch (f) { if (f instanceof Falla && f.estado === 404) return { a: null }; throw f; } }, 'inventario');
  let una = $state.raw<E['AgenteNuevo'] | null>(null);
  const sinAgente = $derived(e.tipo === 'servidor' ? di('equipos.sinAgenteServidor') : di('equipos.sinAgenteComputadora'));
  function alta() {
    ui.pin = { titulo: di('equipos.agenteAltaTitulo', { nombre: e.nombre }), texto: di('equipos.agenteAltaTexto'), boton: di('equipos.agenteDarAlta'),
      hacer: async (pin) => { una = await pedir(api.POST('/equipos/{equipo}/agente', { params: { path, header: { 'X-Pin': pin } } })); await r.cargar(); } };
  }
  function rotar() {
    ui.pin = { titulo: di('equipos.agenteRotarBoton'), texto: di('equipos.agenteRotarTexto'), boton: di('equipos.agenteRotar'), aviso: di('equipos.agenteBroker'),
      hacer: async (pin) => { una = await pedir(api.POST('/equipos/{equipo}/agente/rotar', { params: { path, header: { 'X-Pin': pin } } })); await r.cargar(); } };
  }
  function revocar() {
    ui.pin = { titulo: di('equipos.agenteRevocarBoton'), texto: di('equipos.agenteRevocarTexto'), boton: di('equipos.agenteRevocar'), peligro: true, aviso: di('equipos.agenteBroker'),
      hacer: async (pin) => { await pedir(api.DELETE('/equipos/{equipo}/agente', { params: { path, header: { 'X-Pin': pin } } })); una = null; await r.cargar(); } }; // 202: sigue «revocado» hasta que el broker lo acuse
  }
  const ejemplo = (x: { usuario: string; tema: string }) => di('equipos.agenteEjemplo', { puerto: una?.puerto ?? 8883, usuario: x.usuario, tema: x.tema });
</script>

<section aria-labelledby="agente-h">
  <div class="cabeza"><h2 id="agente-h">{di('equipos.agente')}</h2></div>
  <p class="tenue">{di('equipos.agenteNota')}</p>
  {#if una}
    <fieldset class="una-vez">
      <legend>{di('equipos.agenteClave')}</legend>
      <p class="t-aviso aviso"><Icono n="aviso" t={16} /> <span>{di('equipos.agenteCopiala')}</span></p>
      {#if una.broker === 'pendiente'}<p class="tenue">{di('equipos.agenteClavePendiente')}</p>{/if}
      <div class="fila"><Copiar texto={una.contrasena} nombre={di('equipos.agenteClave')} /><button class="boton chico" onclick={() => (una = null)}>{di('equipos.agenteYaGuarde')}</button></div>
    </fieldset>
  {/if}
  <Cargar {r} filas={2}>
    {#snippet children({ a })}
      {#if !a}
        <p>{sinAgente}</p>
        {#if e.etapa !== 'retirado'}<button class="boton" onclick={alta}><Icono n="mas" t={18} /> {di('equipos.agenteDarAltaBoton')}</button>{/if}
      {:else if a.revocado}
        <p class="t-aviso aviso"><Icono n="reloj" t={16} /> <span>{di('equipos.agenteRevocado', { cuando: fecha(a.revocado) })}</span></p>
        <button class="boton chico" disabled={r.cargando} onclick={r.cargar}>{di('equipos.agentePreguntar')}</button>
      {:else}
        <dl class="datos">
          <div><dt>{di('equipos.agenteUsuario')}</dt><dd class="mono">{a.usuario}</dd></div>
          <div><dt>{di('equipos.agenteTema')}</dt><dd class="mono">{a.tema}</dd></div>
          <div><dt>{di('equipos.agenteCreado')}</dt><dd>{fecha(a.creado)}</dd></div>
          {#if a.rotado}<div><dt>{di('equipos.agenteRotado')}</dt><dd>{fecha(a.rotado)}</dd></div>{/if}
        </dl>
        {#if a.broker === 'aplicado'}<p class="t-ok aviso"><Icono n="ok" t={16} /> <span>{di('equipos.agenteBrokerListo')}</span></p>
        {:else}<p class="t-aviso aviso"><Icono n="reloj" t={16} /> <span>{di('equipos.agenteBrokerPendiente')}</span></p><button class="boton chico" disabled={r.cargando} onclick={r.cargar}>{di('equipos.agentePreguntar')}</button>{/if}
        <p>{a.ultimo ? di('equipos.agenteUltimo', { hace: hace(a.ultimo) }) : di('equipos.agenteSinMensajes')}</p>
        {#if a.descartados}<p class="t-aviso">{di('equipos.agenteDescartados', { n: a.descartados })}</p>{/if}
        <div class="fila"><button class="boton chico" onclick={rotar}>{di('equipos.agenteRotarBoton')}</button><button class="boton chico plano" onclick={revocar}>{di('equipos.agenteRevocarBoton')}</button></div>
        <figure aria-labelledby="agente-ej">
          <figcaption id="agente-ej">{di('equipos.agenteEjemploTitulo')}</figcaption>
          <Copiar texto={ejemplo(a)} nombre={di('equipos.agenteEjemploTitulo')} />
        </figure>
      {/if}
    {/snippet}
  </Cargar>
</section>

<style>
  .cabeza h2 { margin: 0; } section > p { margin: 0.4rem 0 0.9rem; }
  .una-vez { margin: 0 0 1.2rem; padding: 1rem 1.1rem; border: 1px solid var(--metal); border-radius: var(--corte); min-width: 0; }
  legend { padding: 0 0.4rem; font: 400 1.05rem var(--titulos); }
  .aviso { display: flex; gap: 0.45rem; align-items: flex-start; margin: 0.4rem 0 0.8rem; }
  .fila { display: flex; flex-wrap: wrap; gap: 0.5rem; align-items: center; margin: 0.6rem 0; }
  .datos div { display: grid; grid-template-columns: 9rem 1fr; gap: 0.6rem; padding: 0.4rem 0; } dt { color: var(--t2); } dd { margin: 0; overflow-wrap: anywhere; }
  figure { margin: 1.2rem 0 0; } figcaption { color: var(--t2); font-size: 0.9rem; }
  @media (max-width: 520px) { .datos div { grid-template-columns: 1fr; gap: 0.1rem; } }
</style>
