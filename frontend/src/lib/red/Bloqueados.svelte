<script lang="ts" module>
  import { di as di_ } from '#lib/idioma/idioma.svelte';
  import { api as api_, pedir as pedir_, type E as E_ } from '#lib/api/cliente';
  import { curso as curso_ } from '#lib/estado/curso.svelte';
  import { ui as ui_ } from '#lib/estado/ui.svelte';
  /** Desbloquear lo puesto a mano: confirmación con nombre y MAC, y PIN. */
  export const desbloquear = (b: E_['BloqueoWifi'], alFallar: () => void) => (ui_.pin = {
    titulo: di_('red.desbloquearA', { nombre: b.nombre ?? b.mac }), texto: `${di_('red.podraVolver', { mac: b.mac })}${b.quien ? '' : ` ${di_('red.noLoPuso')}`}`, boton: di_('red.desbloquear'),
    hacer: async (pin) => { try { curso_.llega(await pedir_(api_.POST('/red/wifi/bloqueos', { params: { header: { 'X-Pin': pin } }, body: { accion: 'desbloquear', mac: b.mac, nombre: b.nombre, confirmado: true } }))); } catch (f) { alFallar(); throw f; } },
  });
</script>

<script lang="ts">
  // A quién no deja entrar el controlador, leído de él. Nulo es «no se sabe», nunca «ninguno».
  import { di } from '#lib/idioma/idioma.svelte';
  import { untrack } from 'svelte';
  import type { E } from '#lib/api/cliente';
  import { curso } from '#lib/estado/curso.svelte';
  import type { Recurso } from '#lib/estado/recurso.svelte';
  import { sesion } from '#lib/estado/sesion.svelte';
  import { hace, hora, porIdioma } from '#lib/formato';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  let { r }: { r: Recurso<E['BloqueosWifi']> } = $props();
  type B = E['BloqueoWifi'];
  // Quien entra a media: el cambio ya viene en la lista.
  $effect(() => { const c = r.datos?.enCurso; if (c) untrack(() => curso.llega(c)); });
  const o = porIdioma((l) => new Intl.ListFormat(l, { type: 'conjunction' }));
  const FALTA: Record<E['BloqueosWifi']['faltan'][number], () => string> = { direccion: () => di('red.falta_direccion'), usuario: () => di('red.falta_usuario'), llave: () => di('red.falta_llave'), huella: () => di('red.falta_huella'), intocables: () => di('red.falta_intocables') };
  const TIPO: Record<B['tipo'], () => string> = { a_mano: () => di('red.puestoMano'), del_controlador: () => di('red.exclControlador'), no_se_sabe: () => di('red.exclNoSeSabe') };
  const quien = (b: B) => (b.tipo === 'a_mano' && b.quien ? di('red.bloqueadoPor', { quien: b.quien, hace: hace(b.desde) }) : (TIPO[b.tipo] ?? TIPO.no_se_sabe)());
  const tope = (p: E['BloqueosWifi']['porHora']) => (p.quedan === null ? di('red.topeNoSeSabe') : p.quedan ? di('red.quedanHora', { quedan: p.quedan, maximo: p.maximo }) : p.libre ? di('red.topeHasta', { maximo: p.maximo, libre: hora(p.libre) }) : di('red.topeLleno', { maximo: p.maximo }));
  const suelta = (b: B) => desbloquear(b, () => void r.cargar());
</script>

<section aria-labelledby="bloqueados">
  <div class="cabeza"><h2 id="bloqueados">{di('red.bloqueados')}</h2><p>{di('red.bloqueadosNota')}</p></div>
  <Cargar {r} forma="lineas" filas={3}>
    {#snippet children(d)}
      {#if d.estado !== 'listo'}
        <div class="estado" class:alto={d.estado === 'huella'} role="status"><Icono n={d.estado === 'no_configurado' ? 'info' : 'aviso'} t={20} /><div>{#if d.estado === 'huella'}<b>{di('red.noEsElConocido')}</b>{/if}<p>{d.motivo}</p>{#if d.faltan.length}<p class="tenue">{di('red.faltaEnPi', { lista: o().format(d.faltan.map((f) => (Object.hasOwn(FALTA, f) ? FALTA[f]() : f))) })}</p>{/if}</div></div>
      {/if}
      {#if d.estado !== 'no_configurado'}
        <p class="tenue fila">{d.leido ? di('red.leidaHace', { hace: hace(d.leido) }) : ''} {tope(d.porHora)} <button class="boton chico plano" disabled={r.cargando} onclick={() => void r.cargar()}>{di('red.leerOtraVez')}</button></p>
        {#if !d.bloqueados}<p class="apunte"><Icono n="desconocido" t={16} /> {di('red.noSeHaLeido')}</p>
        {:else if !d.bloqueados.length}<p class="vacio">{di('red.nadieBloqueado')}</p>
        {:else}<ul class="lista">{#each d.bloqueados as b (b.mac)}
          <li><div class="crece"><b>{#if b.equipo}<a href="/equipos/{b.equipo}">{b.nombre ?? b.mac}</a>{:else}<a href="/red/expediente/{b.mac}">{b.nombre ?? di('red.sinNombreMac')}</a>{/if}</b> <span class="mono">{b.mac}</span>
            <p class="tenue">{quien(b)}{b.motivo ? `. ${b.motivo}` : ''}</p>
            {#if !b.quien && b.marca}<p class="muy-tenue">{di('red.marcaDice', { marca: b.marca })}</p>{/if}
            {#if b.macPrivada}<p class="muy-tenue">{di('red.macPrivadaPuedeCambiar').trim()}</p>{/if}
            {#if !b.puede && b.motivoNo}<p class="apunte"><Icono n="candado" t={16} /> {b.motivoNo}</p>{/if}</div>
            {#if b.puede && sesion.puede('cambiarBloqueoWifi')}<button class="boton chico" disabled={d.estado !== 'listo'} onclick={() => suelta(b)}>{di('red.desbloquear')}<span class="solo-lector">: {b.nombre ?? b.mac}</span></button>{/if}</li>
        {/each}</ul>{/if}
        <ul class="avisos-b">{#each d.avisos as a, i (i)}<li><Icono n="info" t={16} /> {a}</li>{/each}</ul>
        <details class="plegable"><summary>{di('red.intocables')}</summary>
          <p class="tenue">{d.intocables ? di('red.intocablesNota') : di('red.intocablesNoHay')}</p>
          <ul class="lista">{#each d.intocables ?? [] as i (i.mac)}<li><div class="crece"><b>{i.nombre}</b> <span class="mono">{i.mac}</span>{#if i.porque}<p class="tenue">{i.porque}</p>{/if}</div></li>{/each}</ul>
        </details>
      {/if}
    {/snippet}
  </Cargar>
</section>

<style>
  section { margin-top: 3.4rem; max-width: 62rem; } .lista li { display: flex; flex-wrap: wrap; align-items: center; gap: 0.6rem 1.4rem; padding: 0.9rem 0; border-bottom: 1px solid var(--filo); } .lista .crece { min-width: min(100%, 16rem); } .lista p { margin: 0.15rem 0 0; } .lista b { font-weight: 500; } .mono { color: var(--t2); font-size: 0.88rem; overflow-wrap: anywhere; }
  .estado { display: grid; grid-template-columns: auto 1fr; gap: 0.9rem; padding: 1rem 0 1rem 1rem; margin-bottom: 1rem; border-left: 2px solid var(--filo-fuerte); } .estado p { margin: 0; } .alto { border-color: var(--caido); } .alto > :global(svg) { color: var(--caido); } .avisos-b { display: grid; gap: 0.35rem; margin: 1.2rem 0; color: var(--t2); font-size: 0.88rem; } .avisos-b li { display: flex; align-items: baseline; gap: 0.6rem; } .avisos-b :global(svg) { flex: none; translate: 0 0.15em; }
</style>
