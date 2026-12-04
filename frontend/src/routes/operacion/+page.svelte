<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import { api, pedir, type E } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  import { duracion, hace, num } from '#lib/formato';
  import { usarEquipos } from '#lib/estado/lecturas';
  import { vence } from '#lib/equipos/ficha';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import { FUENTE } from '#lib/operacion/nombres';
  import { esMac } from '#lib/red/eventos';
  import Icono from '#lib/componentes/Icono.svelte';
  import Numero from '#lib/componentes/Numero.svelte';
  import Titulo from '#lib/componentes/Titulo.svelte';
  const r = usar('salud', () => pedir(api.GET('/operacion/salud')), 'salud');
  const rPi = usar('pi', () => pedir(api.GET('/operacion/pi')), 'fuentes');
  const rF = usar('fuentes', () => pedir(api.GET('/ajustes/fuentes')), 'fuentes');
  const rI = usar('internet', () => pedir(api.GET('/operacion/internet')), 'salud');
  const eq = usarEquipos(), vencen = $derived((eq.datos ?? []).filter((e) => e.etapa === 'en_uso' && vence(e) === 'pronto').length);
  const NIVEL = { problema: ['caido', di('operacion.problema')], revisar: ['aviso', di('operacion.revisar')], info: ['info', di('operacion.saber')] } as const;
  const ORDEN = { problema: 0, revisar: 1, info: 2 };
  const cuantos = (l: E['Hallazgo'][], n: E['Hallazgo']['nivel']) => l.filter((h) => h.nivel === n).length;
  const volt = (p: E['SaludPi']) => p.voltajeConocido !== false, freno = (p: E['SaludPi']) => volt(p) && p.frenoConocido !== false;
  const pi = (p: E['SaludPi']) => [volt(p) && p.bajoVoltajeAhora && di('operacion.bajoVoltajeAhora'), freno(p) && p.frenadaAhora && di('operacion.frenadaAhora'), volt(p) && !p.bajoVoltajeAhora && p.bajoVoltajeDesdeArranque && di('operacion.tuvoBajoVoltajeDesde'), freno(p) && !p.frenadaAhora && p.frenadaDesdeArranque && di('operacion.frenoDesdeArranco')].filter(Boolean);
  const pie = (p: E['SaludPi']) => di('operacion.encendidaHace', { discoLibreGb: p.discoLibreGb == null ? '' : di('operacion.gbLibres', { discoLibreGb: num(p.discoLibreGb, 1) }), encendidoH: duracion(p.encendidoH * 60) });
</script>

<Titulo titulo={di('operacion.salud')} />
<div class="dos">
  <div>
    <Cargar {r} vacio={di('operacion.nadaSenalarRedEsta')}>
      {#snippet children(l)}
        <p class="grande">{cuantos(l, 'problema') ? di('operacion.problemas', { n: cuantos(l, 'problema') }) : di('operacion.sinProblemas')}<span class="tenue">, {di('operacion.cosasRevisar', { n: cuantos(l, 'revisar') })}</span></p>
        <ul class="hall">
          {#each [...l].sort((a, b) => ORDEN[a.nivel] - ORDEN[b.nivel]) as h (h.regla + h.objeto)}
            <li class={h.nivel}><span class="ic"><Icono n={NIVEL[h.nivel][0]} t={22} titulo={NIVEL[h.nivel][1]} /></span><div><h3>{#if h.equipo}<a href="/equipos/{h.equipo}">{h.nombre ?? h.objeto}</a>{:else if esMac(h.objeto)}<a href="/red/expediente/{h.objeto}">{h.nombre ?? h.objeto}</a>{:else}{h.nombre ?? h.objeto}{/if}{#if h.nombre && h.objeto === h.puerto}<span class="tenue">, {h.objeto}</span>{/if}</h3><p>{h.que}</p><p class="tenue">{di('operacion.revisa', { revisar: h.revisar.charAt(0).toLowerCase() + h.revisar.slice(1) })}</p>{#if h.puerto}<a href="/red/switch?puerto={encodeURIComponent(h.puerto)}">{di('operacion.ver', { puerto: h.puerto })}</a>{/if}</div></li>
          {/each}
        </ul>
      {/snippet}
    </Cargar>
    {#if vencen}<p class="tenue vencen"><Icono n="reloj" t={16} /> <a href="/equipos?garantia=pronto">{di('operacion.garantiasPorVencer', { n: vencen })}</a></p>{/if}
  </div>
  <div class="col">
    <section><h2>{di('operacion.internet')}</h2><Cargar r={rI} forma="cifras">{#snippet children(n)}
      <dl class="cifras"><div><dt>{di('operacion.latencia')}</dt><dd><Numero v={n.latenciaMs} u="ms" /></dd></div><div><dt>{di('operacion.perdida')}</dt><dd><Numero v={n.perdidaPct} d={1} u="%" /></dd></div><div><dt>{di('operacion.bajadaMedida')}</dt><dd><Numero v={n.bajadaMbps} u="Mb/s" /></dd></div><div><dt>{di('operacion.subidaMedida')}</dt><dd><Numero v={n.subidaMbps} u="Mb/s" /></dd></div></dl>
      {#if n.caidoMin7d != null}<p>{di('operacion.sinInternet7Dias', { caidoMin7d: n.caidoMin7d ? `${num(n.caidoMin7d)} min` : di('operacion.nada') })}</p>{/if}<p class="tenue">{di('operacion.n7Dias30Velocidad', { caidas7d: di('operacion.caidas2', { n: n.caidas7d }), caidas30d: num(n.caidas30d), velocidadMedida: hace(n.velocidadMedida), ultimaCaida: n.ultimaCaida ? di('operacion.ultimaDuro', { minutos: duracion(n.ultimaCaida.minutos) }) : '' })}</p>
    {/snippet}</Cargar></section>
    <section><h2>{di('operacion.servidor2')}</h2><Cargar r={rPi} forma="cifras">{#snippet children(p)}
      <dl class="cifras"><div><dt>{di('operacion.temperatura')}</dt><dd><Numero v={p.temperatura} d={1} u="°C" /></dd></div><div><dt>{di('operacion.memoria')}</dt><dd><Numero v={p.ramPct} u="%" /></dd></div><div><dt>{di('operacion.disco')}</dt><dd><Numero v={p.discoPct} u="%" /></dd></div><div><dt>{di('operacion.carga')}</dt><dd><Numero v={p.carga} d={2} /></dd></div></dl>
      {#each pi(p) as a (a)}<p class="t-aviso fila"><Icono n="aviso" t={16} /> {a}</p>{/each}
      <p class="tenue">{#if !volt(p)}<Icono n="desconocido" t={16} /> {di('operacion.pudoLeerVoltajeSabe')}{:else}{!p.bajoVoltajeAhora && !p.bajoVoltajeDesdeArranque ? di('operacion.buenVoltaje', { p: freno(p) && !p.frenadaAhora && !p.frenadaDesdeArranque ? di('operacion.sinFrenarse') : '' }) : ''}{#if !freno(p)}<Icono n="desconocido" t={16} /> {di('operacion.sabeHaFrenado')}{/if}{/if} {pie(p)}</p>
    {/snippet}</Cargar></section>
    <section><h2>{di('operacion.fuentes')}</h2><Cargar r={rF}>{#snippet children(l)}{@const mal = l.filter((f) => f.estado !== 'ok')}
      <ul>{#each mal as f (f.id)}<li class="fuente"><Icono n={f.estado === 'caido' ? 'caido' : 'aviso'} t={16} /><b>{FUENTE[f.id] ?? f.id}</b><span class="tenue">{f.error ?? di('operacion.sinDetalle')}, {hace(f.ultimaBuena)}</span></li>{/each}</ul>
      <p class="tenue">{di('operacion.leyendoBien', { cuantos: l.length - mal.length, cuantos2: l.length })} <a href="/ajustes/fuentes">{di('operacion.verlasTodas')}</a></p>{/snippet}</Cargar></section>
  </div>
</div>

<style>
  .dos { display: grid; grid-template-columns: minmax(0, 1.4fr) minmax(0, 1fr); gap: 3rem clamp(2rem, 6vw, 7rem); } .col { display: grid; gap: 2.8rem; align-content: start; }
  .grande { font: 300 1.9rem var(--titulos); margin-bottom: 1.6rem; }
  .hall li { display: grid; grid-template-columns: 3rem 1fr; padding: 1.2rem 0; border-top: 1px solid var(--filo); } .hall p { margin: 0.2rem 0 0; } .problema .ic { color: var(--caido); } .revisar .ic { color: var(--aviso); } .info .ic { color: var(--t3); } .hall h3 { font-size: 1.12rem; } .hall a { text-decoration-color: var(--filo-fuerte); text-underline-offset: 0.25em; }
  .vencen { display: flex; align-items: center; gap: 0.6rem; margin-top: 1.4rem; } h2 { margin-bottom: 0.9rem; } .cifras { display: flex; flex-wrap: wrap; gap: 1rem 2.2rem; margin: 0 0 1rem; } dt { font-size: 0.83rem; color: var(--t2); } dd { display: flex; margin: 0; font-size: 1.6rem; line-height: 1.2; }
  .fuente { display: flex; flex-wrap: wrap; align-items: center; gap: 0.3rem 0.8rem; padding: 0.5rem 0; color: var(--aviso); } .fuente b { color: var(--t1); font-weight: 500; }
  @media (max-width: 980px) { .dos { grid-template-columns: minmax(0, 1fr); } }
</style>
