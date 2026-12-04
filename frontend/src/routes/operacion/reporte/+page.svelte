<script lang="ts">
  // El mes, con lo que ya hay. En pantalla y en papel es la misma hoja; no se manda a nadie.
  import { di } from '#lib/idioma/idioma.svelte';
  import { page } from '$app/state';
  import { api, pedir, type E } from '#lib/api/cliente';
  import { enDireccion } from '#lib/estado/direccion';
  import { usar } from '#lib/estado/recurso.svelte';
  import { fechas } from '#lib/formato';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  import Titulo from '#lib/componentes/Titulo.svelte';
  import Reporte from '#lib/operacion/Reporte.svelte';
  const MES = /^\d{4}-(0[1-9]|1[0-2])$/, fMes = fechas({ month: 'long', year: 'numeric', timeZone: 'UTC' });
  const r = usar('reportes', () => pedir(api.GET('/operacion/reportes')));
  let pedido = $state(MES.test(page.url.searchParams.get('mes') ?? '') ? page.url.searchParams.get('mes')! : '');
  const mes = $derived(pedido || (r.datos?.[0]?.mes ?? '')), titulo = $derived(mes ? fMes.format(new Date(`${mes}-15T00:00:00Z`)) : di('operacion.reporte'));
  type Mes = E['Reporte']['mes'];
  const elige = (m: Mes) => { pedido = m; enDireccion({ mes: m }); };
</script>

<Titulo titulo={di('operacion.reporteDe', { mes: titulo })} nota={di('operacion.reporteNota')}>
  {#snippet acciones()}
    {#if r.datos?.length}<label><span class="solo-lector">{di('operacion.mesElige')}</span><select class="campo" value={mes} onchange={(e) => elige(e.currentTarget.value)}>{#each r.datos as m (m.mes)}<option value={m.mes}>{fMes.format(new Date(`${m.mes}-15T00:00:00Z`))}{m.completo ? '' : di('operacion.mesIncompleto')}</option>{/each}{#if mes && !r.datos.some((m) => m.mes === mes)}<option value={mes}>{titulo}</option>{/if}</select></label>{/if}
    <button class="boton" onclick={() => print()}><Icono n="imprimir" t={18} /> {di('operacion.imprimir')}</button>
  {/snippet}
</Titulo>
<Cargar {r} forma="cifras" vacio={di('operacion.sinReportes')}>{#snippet children()}{#if mes}{#key mes}<Reporte {mes} />{/key}{/if}{/snippet}</Cargar>
