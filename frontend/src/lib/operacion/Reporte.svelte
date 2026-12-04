<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import { untrack } from 'svelte';
  import { api, pedir, type E } from '#lib/api/cliente';
  import { ACCION } from '#lib/estado/curso.svelte';
  import { usar } from '#lib/estado/recurso.svelte';
  import { duracion, fecha, fechas, num } from '#lib/formato';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  let { mes }: { mes: string } = $props();
  const r = untrack(() => { const m = mes; return usar(`reporte:${m}`, () => pedir(api.GET('/operacion/reportes/{mes}', { params: { path: { mes: m } } }))); });
  type R = E['Reporte'];
  type C = E['Cobertura'];
  const fDia = fechas({ day: 'numeric', month: 'short', timeZone: 'UTC' });
  const de = { proveedor: () => di('operacion.porProveedor'), casa: () => di('operacion.porLaCasa'), no_se_sabe: () => di('operacion.noSeSabe') } as Record<string, () => string>;
  const CAUSA: Record<string, () => string> = { puerto: () => di('operacion.causaPuerto'), ap: () => di('operacion.causaAp'), ap_fuera: () => di('operacion.causaAp'), luz: () => di('operacion.causaLuz'), varios: () => di('operacion.causaVarios'), fijos: () => di('operacion.causaFijos'), internet: () => di('operacion.causaInternet'), switch: () => di('operacion.causaSwitch'), cambio: () => di('operacion.causaCambio') };
  const dice = (m: Record<string, () => string>, k: string) => (Object.hasOwn(m, k) ? m[k]!() : k);
  const NM = () => di('operacion.noSeMidio'), min = (v: number | null) => (v === null ? NM() : duracion(v)), n = (v: number | null) => (v === null ? NM() : num(v));
  const pct = (v: number | null) => (v === null ? NM() : `${num(v, 2)} %`), gb = (v: number | null) => (v === null ? NM() : `${num(v, 1)} GB`);
  const barras = (x: R) => [
    { titulo: di('operacion.sinInternetDia'), u: 'min', d: 0, l: x.dias.map((d) => d.sinInternet) },
    { titulo: di('operacion.bajadaDia'), u: 'GB', d: 1, l: x.dias.map((d) => d.bajadaGb) },
  ];
</script>

{#snippet cobertura(c: C)}{#if c.motivo || c.pct < 100}<p class="apunte"><Icono n="info" t={16} /> {di('operacion.seMidio', { pct: num(c.pct) })}{c.motivo ? `. ${c.motivo}` : ''}</p>{/if}{/snippet}

<Cargar {r} forma="cifras">
  {#snippet children(x)}
    {#if !x.completo}<p class="apunte"><Icono n="aviso" t={16} /> {di('operacion.mesNoCompleto', { hasta: fecha(x.hasta) })}</p>{/if}
    <section><h2>{di('operacion.internet')}</h2>{@render cobertura(x.internet.cobertura)}
      <dl class="cifras">
        <div class="mayor"><dt>{di('operacion.disponible')}</dt><dd>{pct(x.internet.disponibilidad)}</dd></div>
        <div><dt>{di('operacion.sinInternet')}</dt><dd>{min(x.internet.sinInternet)}</dd></div><div><dt>{di('operacion.porProveedor')}</dt><dd>{min(x.internet.porProveedor)}</dd></div><div><dt>{di('operacion.porLaCasa')}</dt><dd>{min(x.internet.enCasa)}</dd></div>
        <div><dt>{di('operacion.latencia')}</dt><dd>{x.internet.latenciaMs === null ? NM() : `${num(x.internet.latenciaMs)} ms`}</dd></div><div><dt>{di('operacion.bajada')}</dt><dd>{x.internet.bajadaMbps === null ? NM() : `${num(x.internet.bajadaMbps)} Mb/s`}</dd></div><div><dt>{di('operacion.subida')}</dt><dd>{x.internet.subidaMbps === null ? NM() : `${num(x.internet.subidaMbps)} Mb/s`}</dd></div>
      </dl>
      {#each barras(x) as b (b.titulo)}{@const medidos = b.l.filter((v) => v !== null)}{@const max = medidos.length ? Math.max(...medidos) : null}
        <figure><figcaption>{b.titulo}</figcaption><div class="barras dato" role="img" aria-label={max === null ? di('operacion.ningunDiaMedido', { titulo: b.titulo }) : di('operacion.masAltoDe', { titulo: b.titulo, max: num(max, b.d), u: b.u })}>{#each b.l as v, i (i)}<span title="{fDia.format(new Date(`${x.dias[i]!.fecha}T00:00:00Z`))}: {v === null ? di('operacion.noSeMidio') : `${num(v, b.d)} ${b.u}`}" class:hueco={v === null}><i style:height="{max ? ((v ?? 0) / max) * 100 : 0}%"></i></span>{/each}</div><table class="solo-lector"><caption>{b.titulo}</caption><tbody>{#each b.l as v, i (i)}<tr><th scope="row">{fDia.format(new Date(`${x.dias[i]!.fecha}T00:00:00Z`))}</th><td>{v === null ? di('operacion.noSeMidio') : `${num(v, b.d)} ${b.u}`}</td></tr>{/each}</tbody></table><p class="muy-tenue">{max === null ? di('operacion.rayadoSinMedir') : `${di('operacion.masAlto', { max: `${num(max, b.d)} ${b.u}` })}${b.l.includes(null) ? ` · ${di('operacion.rayadoSinMedir')}` : ''}`}</p></figure>
      {/each}
    </section>
    <section><h2>{x.caidas.total === null ? di('operacion.caidasSinMedir') : di('operacion.caidasMes', { n: x.caidas.total })}</h2>{@render cobertura(x.caidas.cobertura)}
      {#if x.caidas.lista.length}<div class="tabla-caja"><table class="tabla fichas"><thead><tr><th>{di('operacion.cuando')}</th><th class="der">{di('operacion.duro')}</th><th>{di('operacion.deQuien')}</th></tr></thead><tbody>{#each x.caidas.lista as c (c.inicio)}<tr><td class="principal nums">{fecha(c.inicio)}</td><td class="der nums" data-e={di('operacion.duro')}>{duracion(c.minutos)}</td><td data-e={di('operacion.deQuien')}>{dice(de, c.de)}</td></tr>{/each}</tbody></table></div>{#if x.caidas.corta}<p class="tenue">{di('operacion.masLargas')}</p>{/if}{:else if x.caidas.total !== null}<p class="tenue">{di('operacion.ningunaCaida')}</p>{/if}
    </section>
    <section><h2>{di('operacion.consumo')}</h2>{@render cobertura(x.consumo.cobertura)}
      <dl class="cifras"><div><dt>{di('operacion.bajada')}</dt><dd>{gb(x.consumo.bajadaGb)}</dd></div><div><dt>{di('operacion.subida')}</dt><dd>{gb(x.consumo.subidaGb)}</dd></div><div><dt>{di('operacion.energiaPoe')}</dt><dd>{x.energia.kwh === null ? NM() : `${num(x.energia.kwh, 1)} kWh`}</dd></div></dl>{@render cobertura(x.energia.cobertura)}
      <h3>{di('operacion.puertosMasMovieron')}</h3>{@render cobertura(x.consumo.coberturaPuertos)}
      {#if x.consumo.puertos.length}<div class="tabla-caja"><table class="tabla fichas"><thead><tr><th>{di('operacion.puerto')}</th><th>{di('operacion.nombre')}</th><th class="der">{di('operacion.consumo')}</th></tr></thead><tbody>{#each x.consumo.puertos as p (p.puerto)}<tr><td class="principal">{p.puerto}</td><td data-e={di('operacion.nombre')}>{p.nombre ?? '—'}</td><td class="der nums" data-e={di('operacion.consumo')}>{gb(p.gb)}</td></tr>{/each}</tbody></table></div>{/if}
    </section>
    <section><h2>{di('operacion.cambios')}</h2>{@render cobertura(x.cambios.cobertura)}
      <dl class="cifras"><div><dt>{di('operacion.deConfiguracion')}</dt><dd>{n(x.cambios.configuracion)}</dd></div><div><dt>{di('operacion.deInventario')}</dt><dd>{num(x.cambios.inventario)}</dd></div><div><dt>{di('operacion.plantillas')}</dt><dd>{num(x.cambios.planes)}</dd></div><div><dt>{di('operacion.programadosHechos')}</dt><dd>{num(x.cambios.programadas.hechas)}</dd></div><div><dt>{di('operacion.programadosNo')}</dt><dd>{num(x.cambios.programadas.noHechas + x.cambios.programadas.fallidas)}</dd></div></dl>
      {#if x.cambios.acciones.length}<ul class="acciones">{#each x.cambios.acciones as a (a.accion)}<li>{ACCION[a.accion] ?? a.accion}: {di('operacion.hechasFallidas', { hechas: a.hechas, fallidas: a.fallidas })}</li>{/each}</ul>{/if}
      {#if x.cambios.lista.length}<div class="tabla-caja"><table class="tabla fichas"><thead><tr><th>{di('operacion.cuando')}</th><th>{di('operacion.que')}</th><th>{di('operacion.quien')}</th></tr></thead><tbody>{#each x.cambios.lista as c, i (c.cuando + i)}<tr><td class="principal nums">{fecha(c.cuando)}</td><td data-e={di('operacion.que')}>{c.que}</td><td data-e={di('operacion.quien')}>{c.quien ?? di('operacion.noSeSabe')}</td></tr>{/each}</tbody></table></div>{#if x.cambios.corta}<p class="tenue">{di('operacion.masNuevos')}</p>{/if}{/if}
    </section>
    <section><h2>{di('operacion.salud')}</h2>{@render cobertura(x.salud.cobertura)}
      {#if x.salud.incidentes?.length}<ul class="acciones">{#each x.salud.incidentes as i (i.causa)}<li>{dice(CAUSA, i.causa)}: {num(i.total)}</li>{/each}</ul>{:else}<p class="tenue">{x.salud.incidentes ? di('operacion.sinIncidentes') : di('operacion.incidentesSinLeer')}</p>{/if}
      {#if x.salud.equipos.length}<div class="tabla-caja"><table class="tabla fichas"><thead><tr><th>{di('operacion.equipo')}</th><th class="der">{di('operacion.vecesCayo')}</th><th class="der">{di('operacion.tiempoCaido')}</th></tr></thead><tbody>{#each x.salud.equipos as e (e.equipo)}<tr><td class="principal">{e.nombre}</td><td class="der nums" data-e={di('operacion.vecesCayo')}>{num(e.caidas)}</td><td class="der nums" data-e={di('operacion.tiempoCaido')}>{duracion(e.minutos)}</td></tr>{/each}</tbody></table></div>{/if}
      {#if x.respaldos.length}<h3>{di('operacion.respaldos')}</h3><ul class="acciones">{#each x.respaldos as b (b.equipo)}<li>{b.nombre}: {b.total === null ? di('operacion.yaNoSeGuardan') : num(b.total)}{b.ultimo ? `, ${di('operacion.elUltimo', { cuando: fecha(b.ultimo) })}` : ''}</li>{/each}</ul>{/if}
    </section>
    <p class="muy-tenue">{di('operacion.reportePie', { zona: x.zona })}</p>
  {/snippet}
</Cargar>

<style>
  section { margin-bottom: 3rem; } h2 { margin-bottom: 0.8rem; } h3 { margin: 1.6rem 0 0.5rem; } .cifras { display: flex; flex-wrap: wrap; align-items: flex-end; gap: 1rem clamp(1.4rem, 3vw, 3.4rem); margin: 0 0 1.4rem; } dt { font-size: 0.85rem; color: var(--t2); } dd { margin: 0; font: 400 1.5rem/1.2 var(--titulos); } .mayor dd { font-size: 2.8rem; font-weight: 300; }
  figure { margin: 0 0 1.4rem; } figcaption { font-size: 0.88rem; color: var(--t2); margin-bottom: 0.4rem; } .barras { display: grid; grid-auto-flow: column; grid-auto-columns: 1fr; gap: 3px; height: 6rem; border-bottom: 1px solid var(--filo-fuerte); } .barras span { display: flex; align-items: flex-end; } .barras i { width: 100%; min-height: 1px; background: var(--metal); } .hueco { background: repeating-linear-gradient(135deg, var(--filo) 0 3px, transparent 3px 7px); } figure p { margin: 0.3rem 0 0; }
  .acciones { margin: 0 0 1.2rem; display: flex; flex-wrap: wrap; gap: 0.3rem 1.8rem; }
</style>
