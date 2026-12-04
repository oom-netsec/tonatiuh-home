<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import { api, pedir } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  import { vivo } from '#lib/estado/vivo.svelte';
  import { duracion } from '#lib/formato';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Numero from '#lib/componentes/Numero.svelte';
  const r = usar('bambu', () => pedir(api.GET('/equipos/bambu')), 'bambu'), b = $derived(vivo.bambu ?? r.datos);
</script>

<Cargar {r} forma="cifras" filas={1}>{#snippet children()}{#if !b?.enLinea}<p class="tenue">{di('paneles.impresoraFuera')}</p>{:else if b.avance != null && b.restanteS}<p class="crece">{b.tarea}</p><p class="n"><Numero v={b.avance} u="%" metal /></p><i class="raya" aria-hidden="true"><b style:transform="scaleX({b.avance / 100})"></b></i><p class="tenue">{di('paneles.faltan', { tiempo: duracion(b.restanteS / 60) })}</p>{:else}<p class="tenue">{di('paneles.noImprime')}</p>{/if}{/snippet}</Cargar>

<style>p { margin: 0 0 0.3rem; } .crece { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; } .n { display: flex; font-size: 2rem; line-height: 1.1; } .raya { display: block; height: 3px; background: var(--filo); } .raya b { display: block; height: 100%; background: var(--metal); transform-origin: left; } .tenue { font-size: 0.8rem; }</style>
