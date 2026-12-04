<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import { api, Falla, pedir, type E } from '#lib/api/cliente';
  import { refrescar, usar } from '#lib/estado/recurso.svelte';
  import { usarEquipos } from '#lib/estado/lecturas';
  import { sesion } from '#lib/estado/sesion.svelte';
  import { ui } from '#lib/estado/ui.svelte';
  import { curso } from '#lib/estado/curso.svelte';
  import { vivo } from '#lib/estado/vivo.svelte';
  import { duracion, hace, hora, mayus, momento, num } from '#lib/formato';
  import { valor } from '#lib/idioma/valores';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Estado from '#lib/componentes/Estado.svelte';
  import PcGrafica from '#lib/equipos/PcGrafica.svelte';
  import Portada from '#lib/equipos/Portada.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  import Numero from '#lib/componentes/Numero.svelte';
  import Titulo from '#lib/componentes/Titulo.svelte';

  const rBambu = usar('bambu', () => pedir(api.GET('/equipos/bambu')), 'bambu');
  const rHp = usar('impresora', () => pedir(api.GET('/equipos/impresora')));
  const rPc = usar('computadoras', () => pedir(api.GET('/equipos/computadoras')), 'computadoras');
  const rRouter = usar('router', () => pedir(api.GET('/equipos/router')));
  const rGit = usar('github', () => pedir(api.GET('/equipos/github')));
  const eq = usarEquipos();
  const nombre = (id: string) => eq.datos?.find((e) => e.id === id)?.nombre ?? di('equipos.equipo2');
  const b = $derived(vivo.bambu ?? rBambu.datos);
  async function luz(encendida: boolean) {
    try {
      await curso.mandar(di('comun.tareaLuz', { nombre: b ? nombre(b.equipo) : '' }), pedir(api.PUT('/equipos/bambu/luz', { body: { encendida } })));
      if (b) vivo.bambu = { ...b, luz: encendida };
    } catch (f) { setTimeout(() => { if (!(f instanceof Falla && curso.yaDijo(f.message))) ui.fallo(f); }, 400); } // el evento de su final puede llegar un instante después
  }
  // Una computadora apagada no es una falla: se dice que no reporta y desde cuándo. Manda cada minuto; 10 sin nada ya es silencio.
  const reporta = (leido: string | null) => !!leido && Date.now() - new Date(leido).getTime() < 6e5;
  function silencio(e: E['Equipo'], leido: string | null) {
    const s = vivo.estados.get(e.id) ?? e.estado, vista = e.interfaces.map((i) => i.vista).filter((v) => v !== null).sort().at(-1) ?? null;
    const fuera = s === 'ok' || s === 'aviso' ? null : ((s === e.estado ? e.estadoDesde : null) ?? vista), cuando = (c: string) => `${desdeCuando(c)} (${hace(c)})`;
    return [leido ? di('equipos.reportaDesde', { leido: cuando(leido) }) : di('equipos.sinReportar'), fuera ? di('equipos.estaApagadaFueraRed', { fuera: cuando(fuera) }) : s === 'ok' || s === 'aviso' ? di('equipos.estaRedPeroLector') : vista ? di('equipos.vioRed', { vista: hace(vista) }) : ''];
  }
  const desdeCuando = (c: string) => { const m = momento(c); return m.includes(',') ? di('equipos.elDia', { m }) : di('equipos.lasHora', { m }); };
  $effect(() => vivo.al('estado', (d) => { if (rPc.datos?.some((c) => c.equipo === d.equipo)) { refrescar('inventario'); refrescar('computadoras'); } }));
  const TINTA: Record<string, string> = { negro: '#5d5a58', cian: '#3fa3b8', magenta: '#b8487f', amarillo: '#d9bd3c' };
  const CIS: Record<string, readonly ['ok' | 'aviso' | 'caido' | 'desconocido', string]> = { success: ['ok', di('equipos.verde')], failure: ['caido', di('equipos.fallo')], timed_out: ['caido', di('equipos.agotoTiempo')], startup_failure: ['caido', di('equipos.arranco')], action_required: ['aviso', di('equipos.pideAlgo')], cancelled: ['desconocido', di('equipos.cancelada')], skipped: ['desconocido', di('equipos.omitida')], neutral: ['desconocido', di('equipos.neutral')], stale: ['desconocido', di('equipos.vieja')], queued: ['desconocido', di('equipos.fila')], requested: ['desconocido', di('equipos.fila')], waiting: ['desconocido', di('equipos.espera')], pending: ['desconocido', di('equipos.espera')], in_progress: ['desconocido', di('equipos.corriendo')] };
  const CI = (e: string) => CIS[e] ?? (['desconocido', mayus(valor(e))] as const);
</script>

{#snippet callada(e: E['Equipo'], leido: string | null)}{@const [a, b] = silencio(e, leido)}<div class="callada" role="status"><p>{a}</p><p class="tenue">{b} <button class="enlace" onclick={rPc.cargar}>{di('equipos.volverLeer')}</button></p></div>{/snippet}
<Titulo titulo={di('equipos.aparatos')} />

<Cargar r={rBambu}>
  {#snippet children()}
    {#if b}
      <section class="bambu">
        <div class="avance">
          <svg data-crece="gira" viewBox="0 0 200 200" aria-hidden="true"><circle class="riel" cx="100" cy="100" r="92" /><circle class="va" cx="100" cy="100" r="92" pathLength="100" stroke-dasharray="{b.avance ?? 0} 100" /></svg>
          <div><Numero v={b.avance} u="%" metal /><span class="tenue">{b.capa != null ? di('equipos.capa', { capa: b.capa, capas: b.capas }) : ''}</span></div>
        </div>
        <div class="que">
          <p class="tenue">{nombre(b.equipo)}</p>
          <h2>{b.tarea ?? mayus(valor(b.estado))}</h2>
          <p>{mayus(valor(b.estado))}{b.restanteS ? di('equipos.faltanTermina', { faltan: duracion(b.restanteS / 60), hora: hora(b.termina) }) : ''}</p>
          <dl class="temps">
            {#if b.boquilla}<div><dt>{di('equipos.boquilla')}</dt><dd><Numero v={b.boquilla.actual} u={di('equipos.c', { objetivo: num(b.boquilla.objetivo) })} /></dd></div>{/if}
            {#if b.cama}<div><dt>{di('equipos.cama')}</dt><dd><Numero v={b.cama.actual} u={di('equipos.c', { objetivo: num(b.cama.objetivo) })} /></dd></div>{/if}
            {#if b.humedadAms != null}<div><dt>{di('equipos.humedadAms')}</dt><dd><Numero v={b.humedadAms} u={di('equipos.n5')} /></dd></div>{/if}
          </dl>
          <ul class="ams">{#each b.ams as a (a.bandeja)}<li class:activa={a.activa}><i style:background={a.color}></i><span>{a.material}</span><span class="muy-tenue">{di('equipos.bandeja', { bandeja: a.bandeja, activa: a.activa ? di('equipos.uso') : '' })}</span></li>{/each}</ul>
          {#each b.errores as x (x)}<p class="t-caido fila"><Icono n="caido" t={16} /> {x}</p>{/each}
          <div class="fila">
            {#if b.luz !== null}{#if sesion.puede('luzBambu')}<button class="boton" aria-pressed={b.luz} onclick={() => luz(!b.luz)}><Icono n="foco" t={18} /> {b.luz ? di('equipos.apagarLuz') : di('equipos.encenderLuz')}</button>{:else}<span class="chip"><Icono n="foco" t={16} /> {b.luz ? di('equipos.luzEncendida') : di('equipos.luzApagada')}</span>{/if}{/if}
            <span class="tenue">{di('equipos.leido', { leido: hace(b.leido), enLinea: b.enLinea ? '' : di('equipos.estaDesconectada') })}</span>
          </div>
        </div>
        {#if b.portada}<Portada tarea={b.tarea} />{/if}
      </section>
    {/if}
  {/snippet}
</Cargar>

<div class="resto">
  <section>
    <h2>{di('equipos.impresoraTinta2')}</h2>
    <Cargar r={rHp}>{#snippet children(d)}<p class="tenue">{d.enLinea ? valor(d.estado) : di('equipos.apagadaFueraRed')}</p><ul>{#each d.tintas as t (t.color)}<li class="tinta"><span>{valor(t.color)}</span><span class="nums" class:t-aviso={(t.porcentaje ?? 100) < 15}>{t.porcentaje == null ? di('equipos.sinDato2') : `${t.porcentaje} %`}</span><i class="raya"><b data-crece="x" style:transform="scaleX({(t.porcentaje ?? 0) / 100})" style:background={TINTA[t.color.toLowerCase()]}></b></i></li>{/each}</ul>{/snippet}</Cargar>
  </section>
  <section class="ancha">
    <Cargar r={rPc} vacio={di('equipos.ningunaComputadoraReporta')}>{#snippet children(l)}{#each l as c (c.equipo)}{@const e = eq.datos?.find((x) => x.id === c.equipo)}<h2>{nombre(c.equipo)}</h2>{#if !reporta(c.leido)}{#if e}{@render callada(e, c.leido)}{/if}{:else}<dl class="temps"><div><dt>{di('equipos.procesador')}</dt><dd><Numero v={c.cpu} u="%" /></dd></div><div><dt>{di('equipos.memoria')}</dt><dd><Numero v={c.ram} u="%" /></dd></div>{#each c.discos?.length ? c.discos : [{ nombre: '', pct: c.disco }] as d (d.nombre)}<div><dt>{di('equipos.disco', { nombre: d.nombre })}</dt><dd class:txt={d.pct == null}>{#if d.pct == null}{di('equipos.sinDato2')}{:else}<Numero v={d.pct} u="%" />{/if}</dd></div>{/each}<div><dt>{di('equipos.encendida')}</dt><dd><Numero v={c.encendidoH} u="h" /></dd></div><div><dt>{di('equipos.ssh')}</dt><dd class="txt">{c.ssh == null ? di('equipos.sinDato2') : c.ssh ? di('equipos.abierto') : di('equipos.cerrado')}</dd></div></dl>{/if}<PcGrafica equipo={c.equipo} />{/each}{/snippet}</Cargar>
  </section>
  <section>
    <h2>{di('equipos.routerEstudio')}</h2>
    <Cargar r={rRouter}>{#snippet children(d)}<p><Estado e={d.enLinea ? 'ok' : 'caido'} /></p><p class="grande"><Numero v={d.clientes} u={di('equipos.clientes')} /></p>{/snippet}</Cargar>
  </section>
  <section class="ancha">
    <h2>{di('equipos.github')}</h2>
    <Cargar r={rGit}>{#snippet children(d)}
      <dl class="temps"><div><dt>{di('equipos.notificaciones')}</dt><dd><Numero v={d.notificaciones} /></dd></div><div><dt>{di('equipos.revisar2')}</dt><dd><Numero v={d.prPorRevisar} /></dd></div><div><dt>{di('equipos.miasAbiertas')}</dt><dd><Numero v={d.prPropios} /></dd></div></dl>
      {#if d.ultima}<p class="tenue">{di('equipos.ultima', { ultima: d.ultima })}</p>{/if}
      <ul>{#each d.ci as c (c.repo)}{@const [e, t] = CI(c.estado)}<li class="ci"><span class="crece">{c.repo}</span><span class="ci-e"><Estado {e} texto={false} /> {t}</span><span class="tenue">{c.cuando ? hace(c.cuando) : ''}</span></li>{:else}<li class="tenue">{di('equipos.ci', { v1: di('equipos.repos', { n: 0 }) })}</li>{/each}</ul>
    {/snippet}</Cargar>
  </section>
</div>

<style>
  .bambu { display: grid; grid-template-columns: minmax(14rem, 21rem) 1fr auto; gap: 2rem clamp(2rem, 5vw, 5rem); align-items: center; padding-bottom: 3rem; margin-bottom: 3rem; border-bottom: 1px solid var(--filo); }
  .avance { position: relative; display: grid; place-items: center; aspect-ratio: 1; } .avance svg { position: absolute; inset: 0; rotate: -90deg; } circle { fill: none; } .riel { stroke: var(--filo); stroke-width: 2; } .va { stroke: var(--metal); stroke-width: 3; }
  .avance div { display: grid; justify-items: center; } .avance :global(.numero) { font-size: clamp(3.4rem, 5vw, 5.2rem); font-weight: 300; } .avance :global(.unidad) { font-size: 1.2rem; }
  .que h2 { font-size: 2rem; font-weight: 300; margin: 0.1rem 0 0.7rem; } .que > p { margin: 0 0 0.4rem; }
  .temps { display: flex; flex-wrap: wrap; gap: 1rem 2.6rem; margin: 1.2rem 0; } dt { font-size: 0.85rem; color: var(--t2); } dd { display: flex; margin: 0; font-size: 1.65rem; line-height: 1.2; } .txt { font-family: var(--titulos); font-size: 1.3rem; align-items: center; }
  .ams { display: flex; flex-wrap: wrap; gap: 0.7rem 1.8rem; margin: 0 0 1.4rem; } .ams li { display: grid; grid-template-columns: auto auto; gap: 0 0.7rem; align-items: center; font-size: 0.88rem; } .ams i { grid-row: 1 / 3; width: 2rem; height: 2rem; border: 1px solid var(--filo-fuerte); } .activa i { box-shadow: 0 0 0 2px #08080a, 0 0 0 3px var(--metal); } .ams .muy-tenue { font-size: 0.78rem; }
  .resto { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 3.2rem clamp(2rem, 4vw, 4.5rem); } .ancha { grid-column: span 2; } h2 { margin-bottom: 0.6rem; }
  .tinta { display: flex; flex-wrap: wrap; justify-content: space-between; padding: 0.55rem 0; } .raya { width: 100%; height: 3px; margin-top: 0.4rem; background: var(--filo); overflow: hidden; } .raya b { display: block; height: 100%; transform-origin: left; }
  .callada { margin: 0.8rem 0 1.6rem; } .callada p { margin: 0 0 0.3rem; }
  .grande { font-size: 2.6rem; } .ci { display: flex; gap: 1.4rem; padding: 0.65rem 0; border-bottom: 1px solid var(--filo); } .ci-e { display: inline-flex; gap: 0.5rem; align-items: center; }
  .ci-e :global(.solo-lector) { display: none; }
  @media (max-width: 980px) { .bambu { grid-template-columns: 1fr; justify-items: start; } .avance { width: min(18rem, 70vw); } .resto { grid-template-columns: minmax(0, 1fr); } .ancha { grid-column: auto; } }
</style>
