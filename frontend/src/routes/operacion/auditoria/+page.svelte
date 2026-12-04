<script lang="ts">
  // Reglas sobre la configuración guardada. Lo que no se sabe no suma ni resta, y se dice.
  import { di } from '#lib/idioma/idioma.svelte';
  import { api, Falla, pedir, type E } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  import { sesion } from '#lib/estado/sesion.svelte';
  import { ui } from '#lib/estado/ui.svelte';
  import { fecha, hace, momento, num } from '#lib/formato';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Copiar from '#lib/componentes/Copiar.svelte';
  import Dialogo from '#lib/componentes/Dialogo.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  import Numero from '#lib/componentes/Numero.svelte';
  import Titulo from '#lib/componentes/Titulo.svelte';
  import { rutaPlantilla } from '#lib/red/plantillas';
  type H = E['HallazgoAuditoria'];
  const r = usar('auditoria', () => pedir(api.GET('/operacion/auditoria')), 'auditoria');
  const GRAVEDAD: readonly H['gravedad'][] = ['alta', 'media', 'baja', 'informativa'];
  const DICE: Record<H['gravedad'], { icono: string; titulo: () => string }> = { alta: { icono: 'caido', titulo: () => di('operacion.gravedadAlta') }, media: { icono: 'aviso', titulo: () => di('operacion.gravedadMedia') }, baja: { icono: 'ok', titulo: () => di('operacion.gravedadBaja') }, informativa: { icono: 'desconocido', titulo: () => di('operacion.gravedadInformativa') } };
  const manda = $derived(sesion.puede('silenciarHallazgo'));
  let calla = $state.raw<{ equipo: string; h: H } | null>(null), motivo = $state(''), error = $state(''), ocupado = $state(false);
  const abre = (equipo: string, h: H) => { motivo = error = ''; calla = { equipo, h }; };
  async function silencia(ev: SubmitEvent) {
    ev.preventDefault();
    const c = calla, m = motivo.trim();
    if (!c || ocupado) return;
    if (m.length < 3) { error = di('operacion.motivoCorto'); return; }
    ocupado = true;
    try { await pedir(api.PUT('/operacion/auditoria/{equipo}/{hallazgo}/silencio', { params: { path: { equipo: c.equipo, hallazgo: c.h.id } }, body: { motivo: m } })); if (calla === c) calla = null; await r.cargar(); } catch (f) { error = f instanceof Falla ? f.message : di('comun.algoFallo'); } finally { ocupado = false; }
  }
  const oye = (equipo: string, h: H) => ui.intentar(async () => { await pedir(api.DELETE('/operacion/auditoria/{equipo}/{hallazgo}/silencio', { params: { path: { equipo, hallazgo: h.id } } })); await r.cargar(); }, di('operacion.yaNoSilenciado'));
</script>

{#snippet hallazgo(a: E['Auditoria'], h: H)}
  <li class="h">
    <div class="que"><Icono n={DICE[h.gravedad]?.icono ?? 'desconocido'} t={18} /><h4>{h.que}</h4><span class="tenue">{h.objeto}</span></div>
    <p class="tenue">{h.porque}</p>
    {#if h.lineas.length}<pre class="lineas">{#if h.bloque && h.lineas[0]?.texto.trim() !== h.bloque}<span class="n"></span><span class="muy-tenue">{h.bloque}</span>
{/if}{#each h.lineas as l (l.n)}<span class="n">{l.n}</span>{l.texto}
{/each}</pre>{:else if h.falta}<p class="apunte"><Icono n="aviso" t={16} /> {h.bloque ? di('operacion.faltaEn', { bloque: h.bloque }) : di('operacion.faltaRenglon')}</p>{/if}
    {#if h.silenciado}<p class="apunte">{di('operacion.silenciadoPor', { motivo: h.silenciado.motivo, quien: h.silenciado.quien, cuando: momento(h.silenciado.cuando) })}</p>{/if}
    {#if !h.silenciado && h.comando.length}<details class="plegable"><summary>{di('operacion.comandoSugerido')}</summary><Copiar texto={h.comando.join('\n')} nombre={h.que} /></details>{/if}
    {#if !h.silenciado && h.revisar}<p>{h.revisar}</p>{/if}
    <div class="fila">
      {#if !h.silenciado && h.plantilla && h.puerto}<a class="boton chico" href={rutaPlantilla(h.puerto, h.plantilla)}>{di('operacion.loArreglaPlantilla', { plantilla: h.plantilla.toUpperCase() })}</a>{/if}
      {#if manda}{#if h.silenciado}<button class="boton chico plano" onclick={() => oye(a.equipo, h)}>{di('operacion.dejarDeSilenciar')}<span class="solo-lector">: {h.que}, {h.objeto}</span></button>{:else}<button class="boton chico plano" onclick={() => abre(a.equipo, h)}>{di('operacion.silenciar')}<span class="solo-lector">: {h.que}, {h.objeto}</span></button>{/if}{/if}
    </div>
  </li>
{/snippet}

<Titulo titulo={di('operacion.auditoria')} nota={di('operacion.auditoriaNota')} />
<Cargar {r} forma="lineas" vacio={di('operacion.auditoriaVacia')}>
  {#snippet children(l)}
    {#each l as a (a.equipo)}
      {@const vivos = a.hallazgos.filter((h) => !h.silenciado)}
      {@const callados = a.hallazgos.filter((h) => h.silenciado)}
      <section>
        <div class="cabeza"><h2>{a.nombre}</h2><p class="tenue">{a.tomado ? di('operacion.respaldoDe', { tomado: fecha(a.tomado), hace: hace(a.tomado) }) : di('operacion.sinRespaldo')}</p></div>
        <dl class="cifras">
          <div class="mayor"><dt>{di('operacion.calificacion')}</dt><dd>{#if a.calificacion === null}<span class="sin">{a.motivo ?? di('operacion.noSeSabe')}</span>{:else}<Numero v={a.calificacion} u={di('operacion.de100')} metal />{/if}</dd></div>
          <div><dt>{di('operacion.reglasRevisadas')}</dt><dd><Numero v={a.revisadas} u={di('operacion.deTotal', { total: num(a.total) })} /></dd></div>
          <div><dt>{di('operacion.cumplen')}</dt><dd><Numero v={a.cumplen} /></dd></div>
          {#each GRAVEDAD.slice(0, 3) as g (g)}<div><dt>{DICE[g].titulo()}</dt><dd><Numero v={vivos.filter((h) => h.gravedad === g).length} /></dd></div>{/each}
        </dl>
        {#each GRAVEDAD as g (g)}{@const x = vivos.filter((h) => h.gravedad === g)}{#if x.length}<h3>{DICE[g].titulo()}</h3><ul>{#each x as h (h.id)}{@render hallazgo(a, h)}{/each}</ul>{/if}{/each}
        {#if !vivos.length && a.calificacion !== null}<p class="t-ok">{di('operacion.nadaPendiente')}</p>{/if}
        {#if a.noSeSabe.length}<h3>{di('operacion.noSeSabe')}</h3><p class="tenue">{di('operacion.noBaja')}</p><ul>{#each a.noSeSabe as x (x.regla)}<li class="h"><div class="que"><Icono n="desconocido" t={18} /><h4>{x.que}</h4></div><p class="tenue">{x.motivo}</p></li>{/each}</ul>{/if}
        {#if callados.length}<details class="plegable callados"><summary>{di('operacion.silenciados', { n: callados.length })}</summary><ul>{#each callados as h (h.id)}{@render hallazgo(a, h)}{/each}</ul></details>{/if}
      </section>
    {/each}
  {/snippet}
</Cargar>

<Dialogo abierto={!!calla} titulo={di('operacion.silenciar')} alCerrar={() => (calla = null)}>
  <form onsubmit={silencia}>
    <p class="tenue">{calla?.h.que}, {calla?.h.objeto}. {di('operacion.silenciarNota')}</p>
    <label class="etiqueta">{di('operacion.motivo')}<input class="campo" bind:value={motivo} maxlength="200" required autocomplete="off" aria-invalid={!!error} /></label>
    {#if error}<p class="error-campo" role="alert">{error}</p>{/if}
    <div class="pie-dialogo"><button type="button" class="boton plano" onclick={() => (calla = null)}>{di('comun.cancelar')}</button><button class="boton principal" disabled={ocupado}>{di('operacion.silenciar')}</button></div>
  </form>
</Dialogo>

<style>
  section { margin-bottom: 4rem; } .cifras { display: flex; flex-wrap: wrap; align-items: flex-end; gap: 1.2rem clamp(1.6rem, 4vw, 4.5rem); margin: 0 0 1.2rem; } dt { font-size: 0.85rem; color: var(--t2); } dd { display: flex; margin: 0; font-size: 1.8rem; line-height: 1.2; } .mayor dd { font-size: 3.4rem; font-weight: 300; line-height: 1.1; } .cabeza { display: flex; flex-wrap: wrap; align-items: baseline; gap: 0.3rem 1.2rem; margin-bottom: 1.2rem; } .cabeza h2, .cabeza p { margin: 0; } h3 { margin: 2.2rem 0 0.4rem; } .sin { font-size: 1rem; color: var(--t2); }
  .h { padding: 1rem 0 1.1rem; border-bottom: 1px solid var(--filo); } .que { display: flex; flex-wrap: wrap; align-items: center; gap: 0.3rem 0.7rem; } .que h4 { margin: 0; font-weight: 500; font-size: 1rem; } .h p { margin: 0.35rem 0; max-width: 60rem; }
  .lineas { margin: 0.6rem 0; padding: 0.7rem 0.9rem; border: 1px solid var(--filo-fuerte); background: #0a0a0c; font: 400 0.84rem/1.6 var(--mono); white-space: pre-wrap; overflow-wrap: anywhere; } .n { display: inline-block; min-width: 2.6rem; color: var(--t3); user-select: none; } .callados { margin-top: 2rem; }
</style>
