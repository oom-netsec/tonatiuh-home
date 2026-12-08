<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import { api, pedir, type E } from '#lib/api/cliente';
  import { refrescar, usar } from '#lib/estado/recurso.svelte';
  import { usarEquipos, usarPorAprobar } from '#lib/estado/lecturas';
  import { sesion } from '#lib/estado/sesion.svelte';
  import { ui } from '#lib/estado/ui.svelte';
  import { hace, ipUtil, momento, sinDato } from '#lib/formato';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  import Titulo from '#lib/componentes/Titulo.svelte';
  import Reemplazo from '#lib/equipos/Reemplazo.svelte';
  import Dialogo from '#lib/componentes/Dialogo.svelte';
  import { tick } from 'svelte';
  const r = usarPorAprobar(), eq = usarEquipos();
  const sin = usar('sin-identificar', () => pedir(api.GET('/red/wifi/sin-identificar')), 'wifi');
  let marcadas = $state<string[]>([]), reemplaza = $state<{ mac: string; viejo: string | null } | null>(null);
  // Audit: a MAC that is no longer pending can't stay ticked.
  $effect(() => { const hay = new Set((r.datos ?? []).map((x) => x.mac)); if (marcadas.some((m) => !hay.has(m))) marcadas = marcadas.filter((m) => hay.has(m)); });
  const aprobar = (macs: string[]) => ui.intentar(async () => { await pedir(api.POST('/equipos/por-aprobar', { body: { macs } })); marcadas = []; refrescar('inventario'); }, di('equipos.aprobadoAvisaComoDesconocido'));
  /** De una misma marca y más de uno. Lo que parece ser un equipo conocido no entra: ese se resuelve aparte. */
  function porMarca(l: E['PorAprobar'][]) {
    const m = new Map<string, string[]>();
    for (const x of l) if (x.fabricante && !x.macCambiadaDe) m.set(x.fabricante, [...(m.get(x.fabricante) ?? []), x.mac]);
    return [...m].filter(([, macs]) => macs.length > 1);
  }
  const todos = (f: string, macs: string[]) => (ui.confirma = { titulo: di('equipos.aprobar4', { cuantos: macs.length, f }), texto: di('equipos.dejanAvisarComoDesconocidos'), boton: di('equipos.aprobar5'), hacer: async () => { await aprobar(macs); } });
  /** El mismo aparato con otra MAC: cambia la de su interfaz con IP puesta y conserva lo demás. */
  // Audit: with several interfaces, which one changed is not guessed: the person picks it.
  let eligeInterfaz = $state<{ e: E['Equipo']; mac: string } | null>(null);
  /** The picker closes first: one modal dialog at a time. */
  async function elegir(x: { e: E['Equipo']; mac: string }, k: number) { eligeInterfaz = null; await tick(); confirmarMac(x.e, x.mac, k); }
  const ponerMac = (e: E['Equipo'], mac: string) => (e.interfaces.length > 1 ? (eligeInterfaz = { e, mac }) : confirmarMac(e, mac, 0));
  const confirmarMac = (e: E['Equipo'], mac: string, donde: number) => (ui.confirma = {
    titulo: di('equipos.cambioMac', { nombre: e.nombre }), texto: [di('equipos.macPasaSerConserva', { mac }), e.interfaces.length > 1 ? di('equipos.enLugarDe', { vieja: e.interfaces[donde]?.mac ?? '' }) : '', (e.flujos ?? []).some((x) => x.secreto === 'puesto') ? di('equipos.macBorraContrasena') : ''].filter(Boolean).join(' '), peligro: (e.flujos ?? []).some((x) => x.secreto === 'puesto'), boton: di('equipos.ponerleEstaMac'),
    hacer: async () => {
      const interfaces = e.interfaces.flatMap((x, k) => (k === donde ? [{ mac, modoIp: x.modoIp, ipEsperada: x.ipEsperada }] : x.mac ? [{ mac: x.mac, modoIp: x.modoIp, ipEsperada: x.ipEsperada }] : []));
      await pedir(api.PATCH('/equipos/{equipo}', { params: { path: { equipo: e.id } }, body: { revision: e.revision, cambios: { nombre: e.nombre, tipo: e.tipo, interfaces } } }));
      refrescar('inventario');
      ui.avisar(di('equipos.tieneMacNueva', { nombre: e.nombre }));
    },
  });
</script>

<Titulo titulo={di('equipos.aprobar2')} nota={di('equipos.aparatosConectaronTuRed')}>
  {#snippet acciones()}{#if marcadas.length && sesion.puede('aprobar')}<button class="boton principal" onclick={() => aprobar(marcadas)}>{di('equipos.aprobar3', { cuantos: marcadas.length })}</button>{/if}{/snippet}
</Titulo>

<Cargar {r} forma="tabla" vacio={di('equipos.nadaNuevoRedTodo')}>
  {#snippet children(l)}
    {#if sesion.puede('aprobar') && porMarca(l).length}<div class="fila marcas">{#each porMarca(l) as [f, macs] (f)}<button class="boton chico" onclick={() => todos(f, macs)}>{di('equipos.aprobarTodos', { f, cuantos: macs.length })}</button>{/each}</div>{/if}
    <ul>
      {#each l as m (m.mac)}{@const cambiada = m.macCambiadaDe ? eq.datos?.find((e) => e.id === m.macCambiadaDe) : undefined}
        <li>
          {#if sesion.puede('aprobar')}<label class="casilla"><input type="checkbox" value={m.mac} bind:group={marcadas} /><span class="solo-lector">{di('equipos.marcar', { mac: m.mac })}</span></label>{/if}
          <div class="quien">{#if cambiada}<b>{di('equipos.pareceSer')} <a href="/equipos/{cambiada.id}">{cambiada.nombre}</a>{di('equipos.macNueva')}</b>{:else}<b>{m.fabricante || di('equipos.fabricanteDesconocido')}</b>{/if}<a class="mono" href="/red/expediente/{m.mac}" aria-label={di('equipos.historia', { mac: m.mac })}>{m.mac}</a>{#if m.macPrivada}<span class="chip"><Icono n="info" t={14} /> {di('equipos.macPrivada')}</span>{/if}</div>
          <dl><div><dt>{di('equipos.direccion')}</dt><dd class="mono">{ipUtil(m.ip) ?? di('equipos.sinIp2')}</dd></div><div><dt>{di('equipos.donde')}</dt><dd>{m.donde}</dd></div><div><dt>{di('equipos.primeraVez2')}</dt><dd>{momento(m.primera)}</dd></div><div><dt>{di('equipos.ultima2')}</dt><dd>{hace(m.ultima)}</dd></div></dl>
          {#if sesion.puede('crearEquipo')}
            <div class="fila">
              {#if cambiada}
                <button class="boton chico principal" onclick={() => ponerMac(cambiada, m.mac)}>{di('equipos.ponerleEstaMac')}</button>
                <button class="boton chico" onclick={() => (reemplaza = { mac: m.mac, viejo: cambiada.id })}>{di('equipos.otroAparatoReemplazarlo')}</button>
              {:else}
                <a class="boton chico principal" href="/equipos/alta?mac={m.mac}">{di('equipos.darAlta')}</a>
                <button class="boton chico" onclick={() => (reemplaza = { mac: m.mac, viejo: null })}>{di('equipos.reemplazaOtro')}</button>
              {/if}
              <button class="boton chico" onclick={() => aprobar([m.mac])}>{di('equipos.soloAprobar')}</button>
            </div>
          {/if}
        </li>
      {/each}
    </ul>
  {/snippet}
</Cargar>

<section>
  <div class="cabeza"><h2>{di('equipos.conectadosWiFiSin')}</h2></div>
  <Cargar r={sin} vacio={di('equipos.todosEstanWiFi')}>
    {#snippet children(l)}<ul>{#each l as c (c.mac)}<li class="chica"><a class="mono" href="/red/expediente/{c.mac}" aria-label={di('equipos.historia', { mac: c.mac })}>{c.mac}</a><span class="crece">{c.ap}{c.banda ? `, ${c.banda}` : ''}</span><span class="nums">{c.rssi === null ? sinDato() : `${c.rssi} dBm`}</span><span class="tenue">{hace(c.desde)}</span></li>{/each}</ul>{/snippet}
  </Cargar>
</section>

{#if reemplaza}<Reemplazo mac={reemplaza.mac} viejo={reemplaza.viejo} equipos={eq.datos ?? []} alCerrar={() => (reemplaza = null)} />{/if}

<style>
  .interfaces { display: grid; gap: 0.5rem; margin: 1rem 0; } .interfaces .boton { width: 100%; justify-content: space-between; gap: 1rem; }
  li { display: grid; grid-template-columns: auto minmax(13rem, 1.1fr) 2fr auto; align-items: center; gap: 1rem 2rem; padding: 1.3rem 0; border-bottom: 1px solid var(--filo); }
  li.chica { display: flex; flex-wrap: wrap; padding: 0.8rem 0; }
  .quien { display: grid; gap: 0.25rem; justify-items: start; } .quien b { font: 400 1.1rem var(--titulos); }
  dl { display: flex; flex-wrap: wrap; gap: 0.6rem 2.2rem; margin: 0; } dt { font-size: 0.8rem; color: var(--t3); } dd { margin: 0; }
  .marcas { margin-bottom: 1rem; } section { margin-top: 3.5rem; }
  @media (max-width: 1200px) { li { grid-template-columns: auto 1fr; } li > dl, li > .fila { grid-column: 1 / -1; } }
</style>

<Dialogo abierto={!!eligeInterfaz} titulo={di('equipos.cualInterfaz')} ancho="34rem" alCerrar={() => (eligeInterfaz = null)}>
  {#if eligeInterfaz}{@const x = eligeInterfaz}
    <p>{di('equipos.cualInterfazTexto', { nombre: x.e.nombre, mac: x.mac })}</p>
    <ul class="interfaces">{#each x.e.interfaces as i, k (k)}<li><button class="boton" onclick={() => elegir(x, k)}><span class="mono">{i.mac ?? di('equipos.sinMacTodavia')}</span>{#if i.ip || i.ipEsperada}<span class="tenue">{i.ip ?? i.ipEsperada}</span>{/if}</button></li>{/each}</ul>
    <div class="pie-dialogo"><button class="boton plano" onclick={() => (eligeInterfaz = null)}>{di('equipos.cancelar')}</button></div>
  {/if}
</Dialogo>
