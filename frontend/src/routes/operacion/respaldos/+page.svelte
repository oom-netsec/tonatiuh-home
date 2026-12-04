<script lang="ts">
  import CabOrden from '#lib/componentes/CabOrden.svelte';
  import OrdenarPor from '#lib/componentes/OrdenarPor.svelte';
  import { Orden } from '#lib/componentes/orden.svelte';
  import { di } from '#lib/idioma/idioma.svelte';
  import { replaceState } from '$app/navigation';
  import { untrack } from 'svelte';
  import { page } from '$app/state';
  import { api, bajar, Falla, pedir, type E } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  import { usarSwitch } from '#lib/estado/lecturas';
  import { curso } from '#lib/estado/curso.svelte';
  import { sesion } from '#lib/estado/sesion.svelte';
  import { ui } from '#lib/estado/ui.svelte';
  import { bytes, fecha, hace } from '#lib/formato';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Dialogo from '#lib/componentes/Dialogo.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  import Titulo from '#lib/componentes/Titulo.svelte';
  import Comparador from '#lib/operacion/Comparador.svelte';

  const r = usar('respaldos', () => pedir(api.GET('/respaldos')), 'respaldos'), sw = usarSwitch();
  let comp = $state.raw<E['Comparacion'] | null>(null), eqComp = $state.raw<E['RespaldosEquipo'] | null>(null), leyendo = $state(''), vista = $state.raw<{ titulo: string; texto: string } | null>(null);
  let lados = $state<Record<string, { a: string; b: string; pa: string; pb: string }>>({});
  const ORIGEN = { boton: di('operacion.mano'), semanal: di('operacion.automatico'), subido: di('operacion.subido') } as const;
  const textos = (e: E['RespaldosEquipo']) => e.respaldos.filter((x) => x.tipo !== 'binario');
  // Pedirle la configuración al equipo (ahora, arranque) le escribe por SNMP: solo quien administra.
  const enVivo = (id: string | null) => id === 'ahora' || id === 'arranque';
  const NO_VIVO = di('operacion.compararCorreAhoraArranque');
  // Lo dice cada equipo (contrato 1.5) o la primera respuesta que lo traiga, si aún no se sabía.
  let vistos = $state<Record<string, string>>({}), notas = $state<Record<string, string>>({});
  const sinCopias = (e: E['RespaldosEquipo']) => e.enVivo === false || e.equipo in vistos;
  const lado = (e: E['RespaldosEquipo']) => lados[e.equipo] ?? (sesion.esAdmin && !sinCopias(e) ? { a: textos(e)[0]?.id ?? 'arranque', b: 'ahora', pa: sw.datos?.puertos[0]?.puerto ?? '', pb: sw.datos?.puertos[1]?.puerto ?? '' } : { a: textos(e)[1]?.id ?? '', b: textos(e)[0]?.id ?? '', pa: sw.datos?.puertos[0]?.puerto ?? '', pb: sw.datos?.puertos[1]?.puerto ?? '' });
  const pon = (e: E['RespaldosEquipo'], c: object) => (lados[e.equipo] = { ...lado(e), ...c });
  const nombreDe = (id: string) => id === 'ahora' ? di('operacion.correAhora2') : id === 'arranque' ? di('operacion.guardadoArranque2') : (() => { const x = eqComp?.respaldos.find((y) => y.id === id); return x ? di('operacion.respaldo2', { tomado: fecha(x.tomado) }) : id; })();

  let nota = $state('');
  async function comparar(e: E['RespaldosEquipo'], a: string, b: string, puertos = false) {
    nota = '';
    delete notas[e.equipo];
    if (sinCopias(e) && (enVivo(a) || enVivo(b))) return; // su motivo ya está a la vista
    if (!sesion.esAdmin && (enVivo(a) || enVivo(b))) { nota = NO_VIVO; return; }
    leyendo = e.equipo;
    try {
      const path = { equipo: e.equipo };
      const d = puertos
        ? await pedir(api.GET('/respaldos/{equipo}/puertos', { params: { path, query: { respaldo: textos(e)[0]?.id ?? '', a, b } } }))
        : await pedir(api.GET('/respaldos/{equipo}/comparar', { params: { path, query: { a, b } } }));
      eqComp = e;
      comp = d;
      scrollTo(0, 0);
      if (!puertos && !enVivo(a) && !enVivo(b)) replaceState(`?${new URLSearchParams({ equipo: e.equipo, a, b })}`, {});
    } catch (f) { alFallar(e, f, f instanceof Falla && f.estado === 502 ? di('operacion.equipoContestoIntentaRespaldo') : undefined); } finally { leyendo = ''; }
  }
  /** Lo que falló se dice junto a su equipo: un aviso flotante tapaba los botones de la fila. */
  function alFallar(e: E['RespaldosEquipo'], f: unknown, texto?: string) {
    if (f instanceof Falla && f.codigo === 'sin_tftp') { vistos[e.equipo] = f.message; delete lados[e.equipo]; } else notas[e.equipo] = texto ?? (f instanceof Falla ? f.message : di('operacion.algoFallo'));
  }
  // Una comparación se puede compartir por su dirección.
  let pedida = false;
  $effect(() => {
    const p = page.url.searchParams, e = r.datos?.find((x) => x.equipo === p.get('equipo')), a = p.get('a'), b = p.get('b');
    if (pedida || !e || !a || !b) return;
    pedida = true;
    // Lo que corre ahora se lee del switch: con un enlace solo queda elegido y se compara a mano. Al que no administra, comparar() le dice que no sin pedir nada.
    if ((enVivo(a) || enVivo(b)) && sesion.esAdmin) untrack(() => { lados[e.equipo] = { ...lado(e), a, b }; });
    else void comparar(e, a, b);
  });
  function cerrar() { comp = null; replaceState(page.url.pathname, {}); }

  const ver = (e: E['RespaldosEquipo'], x: E['Respaldo']) => ui.intentar(async () => { vista = { titulo: `${e.nombre}, ${fecha(x.tomado)}`, texto: (await pedir(api.GET('/respaldos/{equipo}/{respaldo}', { params: { path: { equipo: e.equipo, respaldo: x.id } } }))).texto }; });
  async function tomar(e: E['RespaldosEquipo']) {
    leyendo = e.equipo;
    delete notas[e.equipo];
    try { await curso.mandar(di('comun.tareaRespaldo', { nombre: e.nombre }), pedir(api.POST('/respaldos/{equipo}', { params: { path: { equipo: e.equipo } } }))); await r.cargar(); } catch (f) { alFallar(e, f); } finally { leyendo = ''; }
  }
  const descargar = (e: E['RespaldosEquipo'], x: E['Respaldo']) => (ui.pin = { titulo: di('operacion.descargarRespaldo'), texto: di('operacion.archivoCompletoTraeContrasenas'), boton: di('operacion.descargar'), hacer: (pin) => bajar(`/respaldos/${e.equipo}/${x.id}/archivo`, `${e.equipo}-${x.id}.${x.tipo === 'binario' ? 'bin' : x.tipo === 'json' ? 'json' : 'cfg'}`, pin) });
  const borrar = (e: E['RespaldosEquipo'], x: E['Respaldo']) => (ui.pin = { titulo: di('operacion.borrarRespaldo'), texto: di('operacion.borraSiempre', { nombre: e.nombre, tomado: fecha(x.tomado) }), boton: di('operacion.borrar'), peligro: true, hacer: async (pin) => { await pedir(api.DELETE('/respaldos/{equipo}/{respaldo}', { params: { path: { equipo: e.equipo, respaldo: x.id }, header: { 'X-Pin': pin } } })); await r.cargar(); ui.avisar(di('operacion.borrado')); } });
  async function subir(e: E['RespaldosEquipo'], ev: Event) {
    const inp = ev.currentTarget as HTMLInputElement, f = inp.files?.[0];
    inp.value = '';
    if (!f) return;
    if (f.size > 1048576) { ui.avisar(di('operacion.archivoPasa1Mb'), true); return; }
    const b = new Uint8Array(await f.arrayBuffer());
    let s = '';
    for (let i = 0; i < b.length; i += 8192) s += String.fromCharCode(...b.subarray(i, i + 8192));
    await ui.intentar(async () => { await pedir(api.PUT('/respaldos/{equipo}', { params: { path: { equipo: e.equipo } }, body: { base64: btoa(s) } })); await r.cargar(); }, di('operacion.archivoGuardado'));
  }
  const orden = new Orden<E['Respaldo']>('respaldos', { tomado: (x) => Date.parse(x.tomado), como: (x) => ORIGEN[x.origen], tamano: (x) => x.bytes }); // 1.20: el mismo para cada equipo
</script>

{#if comp}
  <Titulo titulo={eqComp?.nombre ?? di('operacion.comparacion')} />
  <Comparador d={comp} {nombreDe} alCerrar={cerrar} />
{:else}
  <Titulo titulo={di('operacion.respaldos')} nota={di('operacion.configuracionCadaEquipoEntera')} />
  {#if nota}<p class="tenue fila" role="status"><Icono n="info" t={18} /> {nota}</p>{/if}
  <Cargar {r} forma="tabla" vacio={di('operacion.todaviaHayRespaldos')}>
    {#snippet children(l)}
      {#each l as e (e.equipo)}
        {@const ts = textos(e)}
        {@const ld = lado(e)}
        {@const corta = sinCopias(e)}
        {@const opciones = [...(sesion.esAdmin ? [['ahora', di('operacion.correAhora')], ...(e.arranque ? [['arranque', di('operacion.guardadoArranque')]] : [])] : []), ...ts.map((x) => [x.id, di('operacion.respaldo', { tomado: fecha(x.tomado) })])]}
        <section>
          <div class="cabeza">
            <div><h2>{e.nombre}</h2><p>{e.respaldos[0] ? di('operacion.ultimo2', { tomado: hace(e.respaldos[0].tomado) }) : di('operacion.sinRespaldo')}. {e.automatico ? di('operacion.tomaSoloCadaSemana') : di('operacion.dejaRespaldarSoloExporta')}</p></div>
            {#if e.automatico && sesion.puede('tomarRespaldo')}<button class="boton principal" disabled={!!leyendo || corta} aria-describedby={corta ? `motivo-${e.equipo}` : undefined} onclick={() => tomar(e)}><Icono n="guardar" t={18} /> {leyendo === e.equipo ? di('operacion.leyendoEquipo') : di('operacion.tomarRespaldo')}</button>
            {:else if !e.automatico && sesion.puede('subirRespaldo')}<label class="boton subir"><Icono n="subir" t={18} /> {di('operacion.subirArchivo')}<input class="solo-lector" type="file" onchange={(ev) => subir(e, ev)} /></label>{/if}
          </div>
          {#if corta && sesion.esAdmin}<p class="fila motivo" id="motivo-{e.equipo}" role="status"><Icono n="info" t={18} /> <span>{e.enVivoNo ?? vistos[e.equipo]}</span></p>{/if}
          {#if notas[e.equipo]}<p class="fila motivo t-aviso" role="status"><Icono n="aviso" t={18} /> <span>{notas[e.equipo]}</span></p>{/if}
          {#if e.automatico && ts.length && opciones.length > 1}
            <form class="comparar" onsubmit={(ev) => { ev.preventDefault(); void comparar(e, ld.a, ld.b); }}>
              <span>{di('operacion.comparar')}</span>
              <select class="campo" aria-label={di('operacion.primeraConfiguracion')} value={ld.a} onchange={(ev) => pon(e, { a: ev.currentTarget.value })}>{#each opciones as [v, t] (v)}<option value={v} disabled={corta && enVivo(v ?? null)}>{t}</option>{/each}</select>
              <span>{di('operacion.con')}</span>
              <select class="campo" aria-label={di('operacion.segundaConfiguracion')} value={ld.b} onchange={(ev) => pon(e, { b: ev.currentTarget.value })}>{#each opciones as [v, t] (v)}<option value={v} disabled={corta && enVivo(v ?? null)}>{t}</option>{/each}</select>
              <button class="boton" disabled={!!leyendo || ld.a === ld.b || !ld.a || !ld.b || (corta && (enVivo(ld.a) || enVivo(ld.b)))}><Icono n="comparar" t={18} /> {leyendo === e.equipo ? di('operacion.leyendo') : di('operacion.comparar')}</button>
            </form>
            {#if e.arranque && e.equipo === 'switch' && sw.datos && sw.datos.puertos.length > 1}<!-- los puertos a escoger son los del principal -->
              <form class="comparar" onsubmit={(ev) => { ev.preventDefault(); void comparar(e, ld.pa, ld.pb, true); }}>
                <span>{di('operacion.puerto')}</span>
                <select class="campo corto" aria-label={di('operacion.primerPuerto')} value={ld.pa} onchange={(ev) => pon(e, { pa: ev.currentTarget.value })}>{#each sw.datos.puertos as p (p.puerto)}<option value={p.puerto}>{p.puerto} {p.descripcion}</option>{/each}</select>
                <span>{di('operacion.con')}</span>
                <select class="campo corto" aria-label={di('operacion.segundoPuerto')} value={ld.pb} onchange={(ev) => pon(e, { pb: ev.currentTarget.value })}>{#each sw.datos.puertos as p (p.puerto)}<option value={p.puerto}>{p.puerto} {p.descripcion}</option>{/each}</select>
                <button class="boton" disabled={!!leyendo || ld.pa === ld.pb}><Icono n="comparar" t={18} /> {di('operacion.compararPuertos')}</button>
              </form>
            {/if}
          {/if}
          <div class="tabla-caja"><OrdenarPor o={orden} /><table class="tabla fichas">
            <thead><tr><CabOrden o={orden} k="tomado">{di('operacion.tomado')}</CabOrden><CabOrden o={orden} k="como">{di('operacion.como')}</CabOrden><CabOrden o={orden} k="tamano" clase="der">{di('operacion.tamano')}</CabOrden><th></th></tr></thead>
            <tbody>
              {#each orden.ordenar(e.respaldos) as x (x.id)}
                {@const previo = e.respaldos.slice(e.respaldos.indexOf(x) + 1).find((y) => y.tipo !== 'binario')}<!-- el anterior en el tiempo, aunque la tabla esté ordenada por otra cosa -->
                <tr><td class="principal">{fecha(x.tomado)}</td><td data-e={di('operacion.como')}>{ORIGEN[x.origen]}</td><td data-e={di('operacion.tamano')} class="der nums">{bytes(x.bytes)}</td>
                  <td class="der"><div class="fila botones">
                    {#if x.tipo !== 'binario'}<button class="boton chico" onclick={() => ver(e, x)}><Icono n="ojo" t={16} /> {di('operacion.ver2')}<span class="solo-lector">: {fecha(x.tomado)}</span></button>{#if previo}<button class="boton chico" disabled={!!leyendo} onclick={() => comparar(e, previo.id, x.id)}>{di('operacion.cambio')}<span class="solo-lector">: {fecha(x.tomado)}</span></button>{/if}{/if}
                    {#if sesion.puede('descargarRespaldo')}<button class="boton chico icono" aria-label="{di('operacion.descargar')}: {fecha(x.tomado)}" title={di('operacion.descargar')} onclick={() => descargar(e, x)}><Icono n="bajar" t={16} /></button><button class="boton chico icono peligro" aria-label="{di('operacion.borrar')}: {fecha(x.tomado)}" title={di('operacion.borrar')} onclick={() => borrar(e, x)}><Icono n="basura" t={16} /></button>{/if}
                  </div></td></tr>
              {:else}<tr><td colspan="4" class="tenue">{di('operacion.ningunoTodavia')}</td></tr>{/each}
            </tbody>
          </table></div>
        </section>
      {/each}
    {/snippet}
  </Cargar>
{/if}

<Dialogo abierto={!!vista} titulo={vista?.titulo ?? ''} ancho="64rem" alCerrar={() => (vista = null)}>
  <p class="tenue">{di('operacion.contrasenasTapadas')}</p>
  <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
  <pre tabindex="0">{vista?.texto}</pre>
  <div class="pie-dialogo"><button class="boton" onclick={() => (vista = null)}>{di('operacion.cerrar')}</button></div>
</Dialogo>

<style>
  section { margin-bottom: 3.6rem; } .cabeza p { margin-top: 0.3rem; }
  .comparar { display: flex; flex-wrap: wrap; align-items: center; gap: 0.6rem 0.9rem; margin: 0 0 0.9rem; color: var(--t2); } .comparar .campo { width: 19rem; max-width: 100%; } .corto { width: 15rem !important; }
  .motivo { flex-wrap: nowrap; align-items: flex-start; max-width: 60rem; margin: 0 0 1.1rem; } .motivo :global(svg) { flex: none; margin-top: 0.15rem; }
  .tabla-caja { margin-top: 1.4rem; } .botones { justify-content: flex-end; gap: 0.4rem; } .subir { position: relative; }
  .subir:focus-within { outline: 2px solid var(--luz); outline-offset: 3px; }
  pre { max-height: 60vh; overflow: auto; margin: 0; padding: 1rem; border: 1px solid var(--filo); background: #0a0a0c; font: 400 0.82rem/1.6 var(--mono); }
</style>
