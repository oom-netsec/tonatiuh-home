<script lang="ts">
  // Qué se está degradando, con lo que se midió. Nunca dice que algo va a fallar.
  import { di } from '#lib/idioma/idioma.svelte';
  import { api, pedir, type E } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  import { fecha, fechaCorta, hace, num } from '#lib/formato';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  import Titulo from '#lib/componentes/Titulo.svelte';
  import Metrica from '#lib/operacion/Metrica.svelte';
  type T = E['Tendencia'];
  const r = usar('tendencias', () => pedir(api.GET('/operacion/tendencias')));
  const QUE: Record<T['que'], () => string> = { errores: () => di('operacion.tErrores'), descartes: () => di('operacion.tDescartes'), velocidad: () => di('operacion.tVelocidad'), senal: () => di('operacion.tSenal'), cable: () => di('operacion.tCable') };
  const UNIDAD: Record<T['que'], () => string> = { errores: () => di('operacion.uPorDia'), descartes: () => di('operacion.uPorDia'), velocidad: () => 'Mb/s', senal: () => 'dBm', cable: () => '' };
  const VER: Record<T['veredicto'], { icono: string; clase: string; titulo: () => string }> = { se_degrada: { icono: 'aviso', clase: 't-aviso', titulo: () => di('operacion.seDegrada') }, mejora: { icono: 'ok', clase: 't-ok', titulo: () => di('operacion.mejora') }, estable: { icono: 'ok', clase: 'tenue', titulo: () => di('operacion.sigueIgual') } };
  const ORDEN: readonly T['veredicto'][] = ['se_degrada', 'mejora', 'estable'];
  const quien = (x: { nombre: string | null; puerto: string | null; mac: string | null }) => [x.nombre, x.puerto ?? x.mac].filter(Boolean).join(', ');
  const ruta = (x: { equipo: string | null; puerto: string | null; mac: string | null }) => (x.equipo ? `/equipos/${x.equipo}` : x.puerto ? `/red/switch?${new URLSearchParams({ puerto: x.puerto })}` : x.mac ? `/red/expediente/${x.mac}` : null);
</script>

<Titulo titulo={di('operacion.tendencias')} nota={di('operacion.tendenciasNota')} />
<Cargar {r} forma="lineas">
  {#snippet children(d)}
    {#if !d.datos.some((x) => x.veredicto === 'se_degrada')}<p class="t-ok">{di('operacion.nadaSeDegrada')}</p>{/if}
    {#each ORDEN as v (v)}{@const l = d.datos.filter((x) => x.veredicto === v)}{#if l.length}
      <section><h2>{VER[v].titulo()}</h2><ul>{#each l as x (x.id)}<li>
        <div class="cab"><span class={VER[v].clase}><Icono n={VER[v].icono} t={18} /></span><h3>{QUE[x.que]?.() ?? x.que}</h3><span class="tenue">{quien(x)}</span></div>
        <p>{x.motivo}</p>
        <dl><div><dt>{di('operacion.antesDe', { de: fechaCorta(x.antes.desde), a: fechaCorta(x.antes.hasta) })}</dt><dd>{x.antes.valor === null ? '—' : num(x.antes.valor, 1)} <small>{UNIDAD[x.que]?.() ?? x.unidad}</small></dd><dd class="muy-tenue">{di('operacion.muestras', { n: num(x.antes.muestras), dias: x.antes.dias })}</dd></div><div><dt>{di('operacion.ahoraDe', { de: fechaCorta(x.ahora.desde), a: fechaCorta(x.ahora.hasta) })}</dt><dd>{x.ahora.valor === null ? '—' : num(x.ahora.valor, 1)} <small>{UNIDAD[x.que]?.() ?? x.unidad}</small></dd><dd class="muy-tenue">{di('operacion.muestras', { n: num(x.ahora.muestras), dias: x.ahora.dias })}</dd></div></dl>
        <p class="tenue">{di('operacion.regla', { regla: x.regla })} {x.confianza === 'alta' ? di('operacion.confianzaAlta') : di('operacion.confianzaMedia')}{x.desde ? ` ${di('operacion.seVeDesde', { desde: fecha(x.desde) })}` : ''}</p>
        {#if x.puedeSer.length}<p class="apunte"><Icono n="desconocido" t={16} /> {di('operacion.tambienLoExplicaria', { puede: x.puedeSer.join('; ') })}</p>{/if}
        {#if x.cambios.length}<details class="plegable"><summary>{di('operacion.cambiosVistos', { n: x.cambios.length })}</summary><ul class="cam">{#each x.cambios as c (c.cuando)}<li><time class="nums tenue">{fecha(c.cuando)}</time> {c.de ?? '—'} → {c.a ?? '—'}</li>{/each}</ul></details>{/if}
        {#if x.serie}<details class="plegable"><summary>{di('operacion.verGrafica')}</summary><Metrica clave={x.serie.clave} horas={x.serie.horas} nombre={QUE[x.que]?.() ?? x.que} /></details>{/if}
        {#if x.revisar}<p>{x.revisar}.</p>{/if}
        {#if ruta(x)}<a class="boton chico" href={ruta(x)}>{x.equipo ? di('operacion.abrirExpediente') : di('operacion.abrirPuerto')}<span class="solo-lector">: {quien(x)}</span></a>{/if}
      </li>{/each}</ul></section>
    {/if}{/each}
    {#if d.sinHistoria.length}<section><h2>{di('operacion.sinHistoria')}</h2><p class="tenue">{di('operacion.sinHistoriaNota')}</p><ul class="cam">{#each d.sinHistoria as x, i (i)}<li><Icono n="desconocido" t={16} /> <b>{QUE[x.que]?.() ?? x.que}</b> <span>{quien(x)}</span> <span class="tenue">{x.motivo}</span></li>{/each}</ul></section>{/if}
    <p class="muy-tenue">{di('operacion.calculado', { cuando: hace(d.calculado) })}</p>
  {/snippet}
</Cargar>

<style>
  section { margin-bottom: 3.2rem; } h2 { margin-bottom: 0.6rem; } section > ul > li { padding: 1.1rem 0 1.3rem; border-bottom: 1px solid var(--filo); } .cab { display: flex; flex-wrap: wrap; align-items: center; gap: 0.3rem 0.8rem; } .cab h3 { margin: 0; font-size: 1.05rem; font-weight: 500; } p { margin: 0.4rem 0; max-width: 60rem; }
  dl { display: flex; flex-wrap: wrap; gap: 0.8rem 3rem; margin: 0.7rem 0; } dt { font-size: 0.83rem; color: var(--t2); } dd { margin: 0; font: 400 1.5rem/1.25 var(--titulos); } dd.muy-tenue { font: 400 0.8rem var(--texto-f); } small { font-size: 0.85rem; color: var(--t2); }
  .cam li { display: flex; flex-wrap: wrap; align-items: center; gap: 0.2rem 0.9rem; padding: 0.4rem 0; border-bottom: 1px solid var(--filo); } .cam b { font-weight: 500; } time { min-width: 10rem; }
</style>
