<script lang="ts">
  // «En tu red» (contrato 0.1): lo observado, esté o no en el inventario. También es la portada mientras el inventario está vacío.
  import { di } from '#lib/idioma/idioma.svelte';
  import { api, pedir } from '#lib/api/cliente';
  import { refrescar, usar } from '#lib/estado/recurso.svelte';
  import { sesion } from '#lib/estado/sesion.svelte';
  import { ui } from '#lib/estado/ui.svelte';
  import { hace, ipUtil } from '#lib/formato';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Estado from '#lib/componentes/Estado.svelte';
  import Titulo from '#lib/componentes/Titulo.svelte';
  const r = usar('observados', () => pedir(api.GET('/red/observados')), 'inventario');
  const pendientes = $derived((r.datos ?? []).filter((x) => !x.enInventario).length);
  let ocupado = $state(false);
  async function todos() {
    ocupado = true;
    await ui.intentar(async () => { const { aprobados } = await pedir(api.POST('/equipos/por-aprobar/todos')); ui.avisar(di('casa.aprobados', { n: aprobados })); refrescar('inventario'); });
    ocupado = false;
  }
</script>

<Titulo titulo={di('casa.enTuRed')} nota={di('casa.enTuRedNota')}>
  {#snippet acciones()}{#if sesion.puede('aprobarTodos') && pendientes}<button class="boton principal" disabled={ocupado} onclick={todos}>{di('casa.aprobarTodos')}</button>{/if}{/snippet}
</Titulo>
<Cargar {r} forma="tabla" vacio={di('casa.nadaVisto')}>
  {#snippet children(l)}
    <div class="tabla-caja"><table class="tabla fichas">
      <thead><tr><th>{di('comun.nombre')}</th><th>{di('casa.direccion')}</th><th>{di('casa.mac')}</th><th>{di('casa.fabricante')}</th><th>{di('casa.visto')}</th><th>{di('casa.ahora')}</th><th>{di('casa.inventario')}</th></tr></thead>
      <tbody>{#each l as x (x.mac)}<tr>
        <td class="principal">{x.nombreSugerido ?? x.fabricante ?? di('casa.sinNombre')}</td>
        <td data-e={di('casa.direccion')} class="mono">{ipUtil(x.ip) ?? '—'}</td>
        <td data-e={di('casa.mac')}><a class="mono" href="/red/expediente/{x.mac}">{x.mac}</a></td>
        <td data-e={di('casa.fabricante')}>{x.fabricante ?? '—'}</td>
        <td data-e={di('casa.visto')}>{hace(x.vistoUltimo)}</td>
        <td data-e={di('casa.ahora')}><Estado e={x.conectado ? 'ok' : 'desconocido'} texto={false} /> {x.conectado ? di('casa.enLinea') : di('casa.fueraLinea')}</td>
        <td data-e={di('casa.inventario')}>{x.enInventario ? di('casa.enInventario') : di('casa.porAprobar')}</td>
      </tr>{/each}</tbody>
    </table></div>
  {/snippet}
</Cargar>
