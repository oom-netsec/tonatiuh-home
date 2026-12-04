<script lang="ts">
  import CabOrden from '#lib/componentes/CabOrden.svelte';
  import OrdenarPor from '#lib/componentes/OrdenarPor.svelte';
  import { Orden } from '#lib/componentes/orden.svelte';
  import { di } from '#lib/idioma/idioma.svelte';
  import { api, pedir } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  import { duracion, fecha, num, porIdioma } from '#lib/formato';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Numero from '#lib/componentes/Numero.svelte';
  import Titulo from '#lib/componentes/Titulo.svelte';
  const r = usar('energia', () => pedir(api.GET('/operacion/energia')));
  const EFICIENCIA = 0.8; // lo que se pierde al convertir batería a corriente alterna (estimado)
  // Lo escribe cada quien y se queda en su navegador, como en la app de hoy.
  const leer = (k: string) => { try { const v = localStorage.getItem(`tonatiuh.energia.${k}`); return v ? Number(v) : null; } catch { return null; } };
  let precio = $state(leer('precio')), wh = $state(leer('wh')), otros = $state(leer('otros'));
  $effect(() => { for (const [k, v] of Object.entries({ precio, wh, otros })) try { localStorage.setItem(`tonatiuh.energia.${k}`, v == null ? '' : String(v)); } catch { /* solo dura esta visita */ } });
  const moneda = porIdioma((r) => new Intl.NumberFormat(r, { style: 'currency', currency: 'MXN' })); // en pesos, con el formato del idioma (MX$ en inglés)
  const pesos = (k: number) => (precio ? moneda().format(k * precio) : '—');
  const min = (w: number) => (wh && w + (otros ?? 0) > 0 ? (wh * EFICIENCIA * 60) / (w + (otros ?? 0)) : null);
  type P = { puerto: string; descripcion: string; watts: number | null; kwhMes: number | null };
  const orden = new Orden<P>('energia', { puerto: (p) => p.puerto, equipo: (p) => p.descripcion, consumo: (p) => p.watts, watts: (p) => p.watts, mes: (p) => p.kwhMes }); // 1.20
</script>

<Titulo titulo={di('operacion.energia')} nota={di('operacion.switchEntregaCablePuntos')} />
<Cargar {r} forma="cifras">
  {#snippet children(x)}{@const d = x.horas ? x : { ...x, watts: null, kwhMes: null, puertos: x.puertos.map((p) => ({ ...p, watts: null, kwhMes: null })) }}
    <dl class="cifras"><div><dt>{di('operacion.promedioPoe')}</dt><dd><Numero v={d.watts} d={1} u="W" metal /></dd></div><div><dt>{di('operacion.mes')}</dt><dd><Numero v={d.kwhMes} d={1} u="kWh" /></dd></div><div><dt>{di('operacion.cuestaMes')}</dt><dd class="txt">{d.kwhMes == null ? '—' : pesos(d.kwhMes)}</dd></div><div><dt>{di('operacion.upsAguantaria')}</dt><dd class="txt">{d.watts == null || min(d.watts) == null ? '—' : duracion(min(d.watts)!)}</dd></div></dl>
    <p class="tenue">{d.horas ? di('operacion.promedioHorasMedidas', { horas: num(d.horas) }) : di('operacion.nadaMedidoMes')}</p>
    {#each d.huecos ?? [] as h (h.desde)}<p class="tenue">{di('operacion.huecoEnergia', { desde: fecha(h.desde), hasta: fecha(h.hasta) })}</p>{/each}
    <div class="campos">
      <label class="etiqueta">{di('operacion.precioKwh')} <input class="campo" type="number" min="0" step="0.01" bind:value={precio} /></label>
      <label class="etiqueta">{di('operacion.bateriaUpsWh')} <input class="campo" type="number" min="0" bind:value={wh} /><span>{di('operacion.tensionAhEtiqueta')}</span></label>
      <label class="etiqueta">{di('operacion.otrosEquiposW')} <input class="campo" type="number" min="0" bind:value={otros} /><span>{di('operacion.propioSwitchModem')}</span></label>
    </div>
    {@const max = Math.max(1, ...d.puertos.map((p) => p.watts ?? 0))}
    <div class="tabla-caja"><OrdenarPor o={orden} /><table class="tabla fichas"><thead><tr><CabOrden o={orden} k="puerto">{di('operacion.puerto')}</CabOrden><CabOrden o={orden} k="equipo">{di('operacion.equipo')}</CabOrden><CabOrden o={orden} k="consumo" clase="barra-t">{di('operacion.consumo')}</CabOrden><CabOrden o={orden} k="watts" clase="der">{di('operacion.watts')}</CabOrden><CabOrden o={orden} k="mes" clase="der">{di('operacion.mes')}</CabOrden><th class="der">{di('operacion.cuesta')}</th></tr></thead>
      <tbody>{#each orden.ordenar(d.puertos) as p (p.puerto)}<tr><td class="principal">{p.puerto}</td><td data-e={di('operacion.equipo')}>{p.descripcion}</td><td class="barra-t"><i class="raya"><b data-crece="x" style:transform="scaleX({(p.watts ?? 0) / max})"></b></i></td><td data-e={di('operacion.watts')} class="der nums">{p.watts == null ? '—' : `${num(p.watts, 1)} W`}</td><td data-e={di('operacion.mes')} class="der nums">{p.kwhMes == null ? '—' : di('operacion.kwh', { kwhMes: num(p.kwhMes, 1) })}</td><td data-e={di('operacion.cuesta')} class="der nums">{p.kwhMes == null ? '—' : pesos(p.kwhMes)}</td></tr>{:else}<tr><td colspan="6" class="tenue">{di('operacion.ningunPuertoEntregaPoe')}</td></tr>{/each}</tbody></table></div>
  {/snippet}
</Cargar>

<style>
  .cifras { display: flex; flex-wrap: wrap; align-items: flex-end; gap: 1.2rem clamp(1.6rem, 4vw, 4.5rem); margin: 0 0 1.2rem; } dt { font-size: 0.85rem; color: var(--t2); } dd { display: flex; margin: 0; font-size: 1.8rem; line-height: 1.2; } .txt { font-family: var(--titulos); } .cifras div:first-child dd { font-size: 3.4rem; font-weight: 300; line-height: 1.1; }
  .campos { display: grid; grid-template-columns: repeat(auto-fit, minmax(13rem, 1fr)); gap: 1rem 1.6rem; max-width: 60rem; margin: 2rem 0 2.6rem; align-items: start; } .etiqueta span { color: var(--t3); }
  .barra-t { width: 34%; } .raya { display: block; height: 3px; background: var(--filo); overflow: hidden; } .raya b { display: block; height: 100%; background: var(--metal); transform-origin: left; } @media (max-width: 700px) { td.barra-t { display: block !important; width: 100%; } .raya { width: 100%; } }
</style>
