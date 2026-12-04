<script lang="ts">
  import { di, idioma } from '#lib/idioma/idioma.svelte';
  import type { E } from '#lib/api/cliente';
  import { sesion } from '#lib/estado/sesion.svelte';
  import { bps, hace, ipUtil, num, porIdioma, tasa } from '#lib/formato';
  import Icono from '#lib/componentes/Icono.svelte';
  import Numero from '#lib/componentes/Numero.svelte';
  import MenusPuerto from './MenusPuerto.svelte';
  import HistoriaPuerto from './HistoriaPuerto.svelte';
  import { valor, valorPoe } from '#lib/idioma/valores';
  import { curso } from '#lib/estado/curso.svelte';
  import { TEXTO } from './acciones';
  let { p, sw, equipos, disponible, sinLista, alCerrar }: { p: E['Puerto']; sw: E['Switch']; equipos: E['Equipo'][]; disponible?: E['AccionDisponible']; sinLista?: string; alCerrar: () => void } = $props();
  const une = porIdioma((r) => new Intl.ListFormat(r, { type: 'disjunction' }));
  const lista = (l: string[]) => une().format(l.map((a) => (TEXTO[a as keyof typeof TEXTO]?.nombre ?? a).toLowerCase())).replace(/ [ou] /g, (y) => (idioma.actual === 'es' ? ' ni ' : y)); // «no se puede A ni B»: solo en español
</script>

<section class="detalle llega">
  <div class="cabeza">
    <h2>{p.puerto}{p.descripcion ? `, ${p.descripcion}` : ''}</h2>
    <button class="boton chico" onclick={alCerrar}><Icono n="atras" t={16} /> {di('red.todosPuertos')}</button>
  </div>
  <div class="dos">
    <div>
      <dl class="vivas">
        <div><dt>{di('red.entra')}</dt><dd><Numero v={tasa(p.entradaBps).v} d={tasa(p.entradaBps).d} u={tasa(p.entradaBps).u} metal /></dd></div>
        <div><dt>{di('red.sale')}</dt><dd><Numero v={tasa(p.salidaBps).v} d={tasa(p.salidaBps).d} u={tasa(p.salidaBps).u} metal /></dd></div>
      </dl>
      <dl class="datos">
        <div><dt>{di('red.estado')}</dt><dd>{valor(p.estado)}{p.cambioHaceS != null ? di('red.cambio', { hace: hace((sw.leido ? Date.parse(sw.leido) : Date.now()) - p.cambioHaceS * 1000) }) : ''}</dd></div>
        <div><dt>{di('red.enlace')}</dt><dd class:t-aviso={p.lento}>{p.estado === 'arriba' ? `${num(p.mbps)} Mb/s, ${valor(p.duplex)}${p.lento ? di('red.masLentoDeberia') : ''}` : '—'}</dd></div>
        <div><dt>{di('red.vlan')}</dt><dd>{p.troncal ? di('red.troncal') : (p.vlan ?? '—')}</dd></div>
        <div><dt>{di('red.poe')}</dt><dd>{p.poe ? di('red.poeClase', { estado: valorPoe(p.poe.estado), watts: num(p.poe.watts, 1), clase: p.poe.clase }) : di('red.tiene')}</dd></div>
        <div><dt>{di('red.erroresDescartes')}</dt><dd class:t-aviso={!!(p.errores || p.descartes)}>{p.errores == null ? di('red.sinDato') : di('red.erroresYDescartes', { errores: num(p.errores), descartes: num(p.descartes) })}</dd></div>
        {#if p.vecino}<div><dt>{di('red.vecino')}</dt><dd>{p.vecino.nombre}, {p.vecino.puerto} ({p.vecino.plataforma})</dd></div>{/if}
      </dl>
      <h3>{di('red.direccionesDetras')}</h3>
      <ul class="macs">
        {#each p.macs as m (m.mac)}<li><span class="crece">{#if m.equipo}<a href="/equipos/{m.equipo}">{equipos.find((e) => e.id === m.equipo)?.nombre ?? di('red.equipo')}</a>{:else}{di('red.sinIdentificar')}{/if}</span><span class="mono">{ipUtil(m.ip) ?? ''}</span><span class="mono tenue">{m.mac}</span></li>{:else}<li class="tenue">{di('red.ningunaAhora')}</li>{/each}
      </ul>
    </div>
    <div>
      <h3>{di('red.ultimas24Horas')}</h3>
      {#key p.puerto}<HistoriaPuerto puerto={p.puerto} />{/key}
      {#if p.protegido && !disponible?.motivoNo}<p class="nota"><Icono n="candado" t={16} /> {p.protegido.bloquea.length ? di('red.protegido') : di('red.cuidado')}: {p.protegido.aviso}{#if p.protegido.bloquea.length} {di('red.sin', { bloquea: lista(p.protegido.bloquea) })}{/if}</p>{/if}
      {#if disponible?.motivoNo}<p class="nota"><Icono n="candado" t={16} /> {disponible.motivoNo}</p>{/if}
      {#if sesion.puede('ejecutarAccion')}
        <div class="botones">
          {#key p.puerto}<MenusPuerto {p} {sw} {disponible} {sinLista} />{/key}
        </div>
        {#if curso.motivo}<p class="nota"><Icono n="reloj" t={16} /> {curso.motivo}</p>{/if}
        <p class="nota">{di('red.cadaCambioPidePin')} {#if p.entradaBps != null && p.salidaBps != null}{di('red.traficoTotal', { entradaBps: bps(p.entradaBps + p.salidaBps) })}{/if}</p>
      {/if}
    </div>
  </div>
</section>

<style>
  .detalle { margin-top: 2.4rem; }
  .dos { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1.35fr); gap: 2rem clamp(2rem, 4vw, 4.5rem); }
  .vivas { display: flex; gap: 3rem; margin: 0 0 1.4rem; } dt { color: var(--t2); font-size: 0.85rem; } dd { margin: 0; } .vivas dd { font-size: 2.7rem; font-weight: 300; line-height: 1.15; }
  .datos { margin: 0 0 1.8rem; } .datos div { display: flex; justify-content: space-between; gap: 1rem; padding: 0.6rem 0; border-bottom: 1px solid var(--filo); } .datos dd { text-align: right; }
  h3 { margin-bottom: 0.7rem; }
  .macs li { display: flex; flex-wrap: wrap; gap: 0.2rem 1.2rem; padding: 0.55rem 0; border-bottom: 1px solid var(--filo); }
  .botones { display: flex; flex-wrap: wrap; gap: 0.6rem; margin-top: 1.4rem; }
  .nota { display: flex; align-items: center; gap: 0.5rem; margin: 1rem 0 0; font-size: 0.85rem; color: var(--t2); }
  @media (max-width: 900px) { .dos { grid-template-columns: minmax(0, 1fr); } }
</style>
