<script lang="ts">
  import CabOrden from '#lib/componentes/CabOrden.svelte';
  import OrdenarPor from '#lib/componentes/OrdenarPor.svelte';
  import { Orden } from '#lib/componentes/orden.svelte';
  import { di } from '#lib/idioma/idioma.svelte';
  import { api, pedir, type E } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  import { sesion } from '#lib/estado/sesion.svelte';
  import { ui } from '#lib/estado/ui.svelte';
  import { hace, momento } from '#lib/formato';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Titulo from '#lib/componentes/Titulo.svelte';
  const r = sesion.puede('listarSesiones') ? usar('sesiones', () => pedir(api.GET('/ajustes/sesiones'))) : null; // el lector ni lo pide
  const cerrar = (s: E['SesionAbierta']) => (ui.confirma = { titulo: di('ajustes.cerrarEstaSesion'), texto: di('ajustes.tendraVolverEntrar', { usuario: s.usuario, aparato: s.aparato }), boton: di('ajustes.cerrarSesion'), hacer: async () => { await pedir(api.DELETE('/ajustes/sesiones/{sesion}', { params: { path: { sesion: s.id } } })); await r?.cargar(); ui.avisar(di('ajustes.sesionCerrada')); } });
  const orden = new Orden<E['SesionAbierta']>('sesiones', { aparato: (s) => s.aparato, usuario: (s) => s.usuario, desde: (s) => s.desde, abierta: (s) => Date.parse(s.inicio), ultima: (s) => (s.ultima ? Date.parse(s.ultima) : null) }); // 1.20
</script>

<Titulo titulo={di('ajustes.sesiones')} nota={di('ajustes.cadaAparatoPuertaAbierta')} />
{#if !r}<p class="vacio">{di('ajustes.soloQuienAdministraVe2')}</p>{:else}
  <Cargar {r} forma="tabla" vacio={di('ajustes.haySesionesAbiertas')}>{#snippet children(l)}
    <div class="tabla-caja"><OrdenarPor o={orden} /><table class="tabla fichas"><thead><tr><CabOrden o={orden} k="aparato">{di('ajustes.aparato')}</CabOrden><CabOrden o={orden} k="usuario">{di('ajustes.usuario')}</CabOrden><CabOrden o={orden} k="desde">{di('ajustes.desde')}</CabOrden><CabOrden o={orden} k="abierta">{di('ajustes.abierta')}</CabOrden><CabOrden o={orden} k="ultima">{di('ajustes.ultimoUso')}</CabOrden><th></th></tr></thead>
      <tbody>{#each orden.ordenar(l) as s (s.id)}<tr><td class="principal">{s.aparato}{#if s.actual}<span class="chip">{di('ajustes.esta')}</span>{/if}</td><td data-e={di('ajustes.usuario')}>{s.usuario}</td><td data-e={di('ajustes.desde')} class="mono">{s.desde}</td><td data-e={di('ajustes.abierta')}>{momento(s.inicio)}</td><td data-e={di('ajustes.ultimoUso')}>{hace(s.ultima)}</td><td class="der">{#if !s.actual}<button class="boton chico" onclick={() => cerrar(s)}>{di('ajustes.cerrar')}</button>{/if}</td></tr>{/each}</tbody></table></div>
  {/snippet}</Cargar>
{/if}

<style>.chip { margin-left: 0.8rem; }</style>
