<script lang="ts">
  import CabOrden from '#lib/componentes/CabOrden.svelte';
  import OrdenarPor from '#lib/componentes/OrdenarPor.svelte';
  import { Orden } from '#lib/componentes/orden.svelte';
  import { di } from '#lib/idioma/idioma.svelte';
  import { untrack } from 'svelte';
  import { page } from '$app/state';
  import { enDireccion } from '#lib/estado/direccion';
  import { api, pedir, type E } from '#lib/api/cliente';
  import { Paginas } from '#lib/estado/paginas.svelte';
  import { momento } from '#lib/formato';
  import Pie from '#lib/componentes/Pie.svelte';
  import Linea from '#lib/operacion/Linea.svelte';
  import Titulo from '#lib/componentes/Titulo.svelte';
  const pide = page.url.searchParams, nivelPedido = pide.get('severidad') ?? '';
  let emisor = $state(pide.get('emisor') ?? ''), severidad = $state(/^[0-7]$/.test(nivelPedido) ? nivelPedido : '');
  const filtra = () => enDireccion({ emisor, severidad });
  const log = new Paginas<E['Syslog']>((cursor) => pedir(api.GET('/operacion/syslog', { params: { query: { limite: 100, cursor, emisor: emisor || undefined, severidad: severidad === '' ? undefined : Number(severidad) } } })));
  $effect(() => { void emisor; void severidad; void log.empezar(); });
  const SEV = [di('operacion.emergencia'), di('operacion.alerta'), di('operacion.critico'), di('operacion.error'), di('operacion.aviso'), di('operacion.notable'), di('operacion.informativo'), di('operacion.depuracion')];
  let emisores = $state<string[]>(untrack(() => (emisor ? [emisor] : [])));
  $effect(() => { const s = [...new Set([...emisores, ...log.datos.map((x) => x.emisor)])]; if (s.length !== emisores.length) emisores = s.sort(); });
  const orden = new Orden<E['Syslog']>('syslog', { cuando: (x) => Date.parse(x.cuando), emisor: (x) => x.emisor, severidad: (x) => x.severidad, mensaje: (x) => x.texto }); // 1.20: ordena lo cargado
</script>

<Titulo titulo={di('operacion.cambios')} nota={di('operacion.quienTocoConfiguracionEquipos')} />
<section>
  <h2>{di('operacion.configuracion')}</h2>
  <Linea />
</section>
<section>
  <div class="cabeza"><h2>{di('operacion.syslog')}</h2>
    <div class="fila"><label><span class="solo-lector">{di('operacion.emisor')}</span><select class="campo" bind:value={emisor} onchange={filtra}><option value="">{di('operacion.todosEmisores')}</option>{#each emisores as e (e)}<option>{e}</option>{/each}</select></label>
      <label><span class="solo-lector">{di('operacion.severidad')}</span><select class="campo" bind:value={severidad} onchange={filtra}><option value="">{di('operacion.cualquierSeveridad')}</option>{#each SEV as s, i (s)}<option value={String(i)}>{di('operacion.peor', { s })}</option>{/each}</select></label></div></div>
  <div class="tabla-caja">{#if orden.col}<p class="tenue">{di('comun.ordenaLoCargado')}</p>{/if}<OrdenarPor o={orden} /><table class="tabla fichas">
    <thead><tr><CabOrden o={orden} k="cuando">{di('operacion.cuando')}</CabOrden><CabOrden o={orden} k="emisor">{di('operacion.emisor')}</CabOrden><CabOrden o={orden} k="severidad">{di('operacion.severidad')}</CabOrden><CabOrden o={orden} k="mensaje">{di('operacion.mensaje')}</CabOrden></tr></thead>
    <tbody>{#each orden.ordenar(log.datos) as x, i (x.cuando + i)}<tr><td class="principal nums">{momento(x.cuando)}</td><td data-e={di('operacion.emisor')}>{x.emisor}</td><td data-e={di('operacion.severidad')} class:t-caido={x.severidad <= 3} class:t-aviso={x.severidad === 4}>{SEV[x.severidad] ?? x.severidad}</td><td data-e={di('operacion.mensaje')}><span>{#if x.codigo}<span class="mono oro cod">{x.codigo}</span>{/if}<span class="mono">{x.texto}</span></span></td></tr>{/each}</tbody>
  </table></div>
  <Pie p={log} vacio={di('operacion.ningunMensajeEsosFiltros')} />
</section>

<style>
  .cod { margin-right: 0.7em; }
  section { margin-bottom: 3.4rem; } h2 { margin-bottom: 0.8rem; } .cabeza h2 { margin: 0; } .cabeza { align-items: center; } .cabeza .campo { min-width: 12rem; }
</style>
