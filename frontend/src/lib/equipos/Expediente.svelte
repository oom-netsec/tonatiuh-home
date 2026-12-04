<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import { untrack } from 'svelte';
  import Letras from '#lib/movimiento/Letras.svelte';
  import { goto } from '$app/navigation';
  import { api, pedir, type E } from '#lib/api/cliente';
  import { refrescar, usar } from '#lib/estado/recurso.svelte';
  import { usarEquipos, usarPorAprobar } from '#lib/estado/lecturas';
  import { sesion } from '#lib/estado/sesion.svelte';
  import { ui } from '#lib/estado/ui.svelte';
  import { vivo } from '#lib/estado/vivo.svelte';
  import { cambios } from '#lib/cambios';
  import { direccion, ETAPA, hace, ipUtil, momento, tipo } from '#lib/formato';
  import { aterrizar } from '#lib/vuelo';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Estado from '#lib/componentes/Estado.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  import { borrar, reactivar } from './retiro';
  import Bloquear from '#lib/red/Bloquear.svelte';
  import { page } from '$app/state';
  import { desdeValido, nombreRuta } from '#lib/regreso';
  import { sePuedeBloquear } from '#lib/red/fichaWifi';
  import EditarEquipo from './EditarEquipo.svelte';
  import Ficha from './Ficha.svelte';
  import AgenteEquipo from './AgenteEquipo.svelte';
  import Historia from './Historia.svelte';
  import Presencia from './Presencia.svelte';
  import Reemplazo from './Reemplazo.svelte';
  import Secreto from './Secreto.svelte';
  import SelectorLugar from './SelectorLugar.svelte';

  let props: { id: string } = $props();
  const id = untrack(() => props.id), path = { equipo: id };
  const r = usar(`equipo:${id}`, () => pedir(api.GET('/equipos/{equipo}', { params: { path } })), 'inventario');
  const desde = $derived(desdeValido(page.url.searchParams.get('desde'), page.url.origin)); // regreso adaptativo (1.20)
  const rWifi = usar('clientes', () => pedir(api.GET('/red/wifi/clientes')), 'wifi'); // 1.19: lo del TP-Link no se bloquea desde aquí
  const rExp = usar(`expediente:${id}`, () => pedir(api.GET('/equipos/{equipo}/expediente', { params: { path, query: { dias: 7 } } })), 'wifi');
  const rRev = usar(`revisiones:${id}`, async () => (await pedir(api.GET('/equipos/{equipo}/revisiones', { params: { path, query: { limite: 30 } } }))).datos, 'inventario');
  const eq = usarEquipos(), pa = usarPorAprobar();
  let bloquea = $state<string | null>(null), edita = $state(false), reemplaza = $state(false), secreto = $state(false), mueve = $state(false), lugar = $state.raw<E['Lugar'] | null>(null);
  const VIG = { ping: di('equipos.ping'), tcp: di('equipos.puertoTcp'), fuente: di('equipos.propiaFuente'), ninguna: di('equipos.vigila2') } as const;
  const MODO = { fija: di('comun.fija'), reserva: di('comun.reserva'), dhcp: 'DHCP', ninguna: di('equipos.sinIp2') } as const;

  const retirar = (e: E['Equipo']) => (ui.confirma = { titulo: di('equipos.retirar2', { nombre: e.nombre }), texto: di('equipos.saleMapasVigilanciaConserva'), boton: di('equipos.retirar'), hacer: async () => { await pedir(api.POST('/equipos/{equipo}/retiro', { params: { path } })); refrescar('inventario'); ui.avisar(di('equipos.retirado')); } });
  const guardarLugar = () => ui.intentar(async () => { await pedir(lugar ? api.PUT('/equipos/{equipo}/lugar', { params: { path }, body: lugar }) : api.DELETE('/equipos/{equipo}/lugar', { params: { path } })); mueve = false; refrescar('inventario'); }, lugar ? di('equipos.lugarGuardado') : di('equipos.estaPlano'));
  const deshacer = (v: E['Revision']) => (ui.confirma = { titulo: di('equipos.deshacerEsteCambio'), texto: di('equipos.quedaAnotadoBitacora', { resumen: v.resumen, quien: v.quien, cuando: momento(v.cuando) }), boton: di('equipos.deshacer'), hacer: async () => { await pedir(api.POST('/revisiones/{revision}/deshacer', { params: { path: { revision: v.id } } })); refrescar('inventario'); ui.avisar(di('equipos.deshecho2')); } });
</script>

<Cargar {r} filas={8}>
  {#snippet children(e)}
    {@const est = vivo.estados.get(e.id) ?? e.estado}
    <header>
      <a class="enlace vuelta" href={desde ?? '/equipos'} onclick={() => { try { if (desde) sessionStorage.setItem('tonatiuh.volver', desde); } catch { /* sin scroll */ } }}>← {desde ? nombreRuta(desde) : di('equipos.equipos')}</a>
      <div class="alto">
        <span class="marco" {@attach aterrizar(id)}><Icono n={e.icono} t={52} /></span>
        <div class="crece">
          <h1><Letras texto={e.nombre} /></h1>
          <p class="sub"><span>{tipo(e.tipo)}{e.modelo ? `, ${e.modelo}` : ''}</span>{#if e.etapa === 'retirado'}<span class="chip">{ETAPA.retirado}</span>{:else}<span class="est"><Estado e={est} />{#if e.estadoDesde}<span class="tenue">{hace(e.estadoDesde)}</span>{/if}</span>{/if}</p>
        </div>
        {#if sesion.puede('editarEquipo')}
          <div class="fila">
            {#if e.etapa === 'retirado'}<button class="boton" onclick={() => reactivar(e)}>{di('equipos.reactivar')}</button><button class="boton peligro" onclick={() => borrar(e, () => void goto('/equipos'))}>{di('equipos.borrar')}</button>
            {:else}<button class="boton principal" onclick={() => (edita = true)}><Icono n="lapiz" t={18} /> {di('equipos.editar2')}</button><button class="boton" onclick={() => (reemplaza = true)}>{di('equipos.reemplazar')}</button><button class="boton" onclick={() => retirar(e)}>{di('equipos.retirar')}</button>{/if}
          </div>
        {/if}
      </div>
      <hr class="horizonte" />
    </header>

    <div class="cols">
      <div class="col">
        <section>
          <h2>{di('equipos.interfaces')}</h2>
          {#each e.interfaces as i (i.id)}{@const d = direccion([i])}
            <dl class="datos">
              <div><dt>{di('equipos.ip')}</dt><dd><span class="mono">{d?.ip ?? di('equipos.sinIp2')}</span> {#if ipUtil(i.ip) || i.ipEsperada || i.modoIp !== 'ninguna'}<span class="tenue">{MODO[i.modoIp]}</span>{/if}{#if !ipUtil(i.ip) && i.ipEsperada}<span class="tenue bloque">{di('equipos.ahoraVeRed', { ip: i.ip ? di('equipos.pusoDireccionSirve') : '' })}</span>{/if}{#if d?.veEn}<span class="t-aviso bloque"><Icono n="aviso" t={14} /> {di('equipos.ve', { veEn: d.veEn })}</span>{/if}</dd></div>
              <div><dt>{di('equipos.mac')}</dt><dd><span class="mono">{i.mac ?? '—'}</span>{#if i.macPrivada}<span class="tenue bloque">{di('equipos.privadaPuedeCambiar')}</span>{/if}{#if i.mac}<a class="bloque" href="/red/expediente/{i.mac}">{di('equipos.senalSusMovimientos')}</a>{#if sesion.puede('cambiarBloqueoWifi') && e.etapa !== 'retirado' && sePuedeBloquear(i.mac, rWifi.datos ?? [])}<button class="enlace bloque" onclick={() => (bloquea = i.mac)}>{di('red.bloquearPuntos')}</button>{/if}{/if}</dd></div>
              <div><dt>{di('equipos.fabricante')}</dt><dd>{i.fabricante || '—'}</dd></div>
              <div><dt>{di('equipos.conectado')}</dt><dd>{i.donde ?? '—'}</dd></div>
              <div><dt>{di('equipos.visto')}</dt><dd>{hace(i.vista)}</dd></div>
            </dl>
          {:else}<p class="tenue">{di('equipos.todaviaSinInterfacesApareceran')}</p>{/each}
        </section>
        <section>
          <h2>{di('equipos.vigilanciaPapel')}</h2>
          <dl class="datos">
            <div><dt>{di('equipos.vigila')}</dt><dd>{VIG[e.vigilancia.tipo]}{e.vigilancia.puerto ? ` ${e.vigilancia.puerto}` : ''}</dd></div>
            <div><dt>{di('equipos.contesta')}</dt><dd>{e.vigilancia.seApagaAProposito ? di('equipos.normalApagaProposito') : di('equipos.falla')}</dd></div>
            <div><dt>{di('equipos.papelRed')}</dt><dd>{[e.rolRed.ap && di('equipos.puntoAcceso'), e.rolRed.presencia && di('comun.presenciaMin'), e.rolRed.puntoFijo && di('equipos.puntoFijo'), e.rolRed.emisorSyslog && di('equipos.mandaSyslog2')].filter(Boolean).join(', ') || di('equipos.ninguno')}</dd></div>
            <div><dt>{di('equipos.dueno')}</dt><dd>{e.dueno || '—'}</dd></div>
            {#if e.flujos.length}<div><dt>{di('equipos.video')}</dt><dd>{di('equipos.flujos', { n: e.flujos.length })}, {e.flujos.every((f) => f.secreto === 'puesto') ? di('equipos.contrasenaPuesta') : di('equipos.faltaContrasena')}{#if sesion.puede('ponerSecreto')}<button class="enlace poner" onclick={() => (secreto = true)}>{di('equipos.poner')}</button>{/if}</dd></div>{/if}
            {#if e.notas}<div><dt>{di('equipos.notas')}</dt><dd>{e.notas}</dd></div>{/if}
          </dl>
        </section>
        <Ficha {e} alEditar={sesion.puede('editarEquipo') && e.etapa !== 'retirado' ? () => (edita = true) : undefined} />
        {#if sesion.puede('crearAgente') && ['computadora', 'laptop', 'servidor'].includes(e.tipo)}<AgenteEquipo {e} />{/if}
        <section>
          <h2>{di('equipos.cambios')}</h2>
          <Cargar r={rRev} vacio={di('equipos.nadieHaCambiado')}>
            {#snippet children(l)}
              <ul class="revs">{#each l as v (v.id)}
                <li><div class="fila entre"><span><b>{v.resumen}</b> <span class="tenue">{v.quien}, {momento(v.cuando)}</span></span>{#if v.deshecha}<span class="chip">{di('equipos.deshecho')}</span>{:else if sesion.puede('deshacer')}<button class="boton chico" onclick={() => deshacer(v)}><Icono n="deshacer" t={16} /> {di('equipos.deshacer')}</button>{/if}</div>
                  {#each cambios(v.antes, v.despues) as d (d.k)}<p class="dif"><span class="muy-tenue">{d.k}</span> <s>{d.a}</s> <Icono n="flecha" t={12} /> <span>{d.d}</span></p>{/each}</li>{/each}</ul>
            {/snippet}
          </Cargar>
        </section>
      </div>

      <div class="col">
        <section>
          <div class="cabeza"><h2>{di('equipos.lugar')}</h2>{#if sesion.puede('moverEquipo') && e.etapa !== 'retirado'}{#if mueve}<span class="fila"><button class="boton chico plano" onclick={() => (mueve = false)}>{di('equipos.cancelar')}</button><button class="boton chico principal" disabled={!lugar && !e.lugar} onclick={guardarLugar}>{di('equipos.guardarLugar')}</button></span>{:else}<button class="boton chico" onclick={() => { lugar = e.lugar; mueve = true; }}><Icono n="mover" t={16} /> {e.lugar ? di('equipos.mover') : di('equipos.ponerloPlano')}</button>{/if}{/if}</div>
          {#if mueve}<SelectorLugar bind:lugar nombre={e.nombre} />{:else if e.lugar}<SelectorLugar lugar={e.lugar} edita={false} nombre={e.nombre} />{:else}<p class="tenue">{di('equipos.sinLugarFijo')}</p>{/if}
        </section>
        {#if e.rolRed.presencia}<section><Presencia equipo={id} /></section>{/if}
        <section>
          <div class="cabeza"><h2>{di('equipos.expediente')}</h2><p>{di('equipos.ultimos7Dias')}</p></div>
          <Cargar r={rExp} vacio={di('equipos.sinHistorialTodavia')} esVacio={(x) => !x.primera}>
            {#snippet children(x)}
              <Historia {x} />
            {/snippet}
          </Cargar>
        </section>
      </div>
    </div>

    {#if edita}<EditarEquipo equipo={e} alCerrar={() => (edita = false)} />{/if}
    {#if bloquea}{#key bloquea}<Bloquear mac={bloquea} alCerrar={() => (bloquea = null)} />{/key}{/if}
    {#if reemplaza}<Reemplazo viejo={e.id} equipos={eq.datos ?? []} porAprobar={pa.datos ?? []} alCerrar={() => (reemplaza = false)} />{/if}
    {#if secreto}<Secreto equipo={e} alCerrar={() => (secreto = false)} />{/if}
  {/snippet}
</Cargar>

<style>
  header { padding: clamp(1.2rem, 3vh, 2.4rem) 0 2rem; } .vuelta { display: inline-block; margin-bottom: 1.2rem; }
  .alto { display: flex; flex-wrap: wrap; align-items: center; gap: 1.2rem 1.8rem; margin-bottom: 1.8rem; } .alto .crece { min-width: 15rem; }
  .marco { display: grid; place-items: center; width: 6.2rem; height: 6.2rem; flex: none; border: 1px solid var(--hondo); border-radius: 14px; corner-shape: bevel; color: var(--metal); background: linear-gradient(180deg, #17161a, #0b0b0d); box-shadow: inset 0 1px 0 rgb(255 244 207 / 0.25); }
  .sub { display: flex; flex-wrap: wrap; align-items: center; gap: 0.4rem 1.6rem; margin: 0.6rem 0 0; color: var(--t2); } .est { display: inline-flex; gap: 0.7rem; }
  .cols { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1.25fr); gap: 2.6rem clamp(2rem, 5vw, 5.5rem); } .col { display: grid; gap: 2.8rem; align-content: start; min-width: 0; }
  h2 { margin-bottom: 0.6rem; } .cabeza h2 { margin: 0; } .cabeza { align-items: center; min-height: 2.4rem; }
  .datos { margin: 0 0 1rem; } .datos div { display: grid; grid-template-columns: 9rem 1fr; gap: 1rem; padding: 0.65rem 0; border-bottom: 1px solid var(--filo); } dt { color: var(--t2); font-size: 0.88rem; } dd { margin: 0; overflow-wrap: anywhere; } .bloque { display: flex; align-items: center; gap: 0.4rem; font-size: 0.85rem; } a.bloque, button.bloque { min-height: 1.75rem; }
  .poner { margin-left: 0.8rem; }
  .revs li { padding: 0.8rem 0; border-bottom: 1px solid var(--filo); } .revs b { font-weight: 500; } .dif { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem; margin: 0.35rem 0 0; font-size: 0.86rem; overflow-wrap: anywhere; } .dif s { color: var(--t3); }
  @media (max-width: 980px) { .cols { grid-template-columns: minmax(0, 1fr); } } @media (max-width: 620px) { .marco { width: 4.4rem; height: 4.4rem; } .datos div { grid-template-columns: 7rem 1fr; } }
</style>
