<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import { usarSwitch } from '#lib/estado/lecturas';
  import { valor, valorPoe } from '#lib/idioma/valores';
  import { vivo } from '#lib/estado/vivo.svelte';
  import { bps, num } from '#lib/formato';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  let { puerto }: { puerto: string } = $props();
  const r = usarSwitch(), t = $derived(vivo.trafico.get(puerto));
</script>

<Cargar {r} forma="lineas" filas={2}>{#snippet children(s)}{@const p = s.puertos.find((x) => x.puerto === puerto)}
  {#if s.error}<p class="t-aviso"><Icono n="aviso" t={16} /> {di('paneles.lecturaFallo', { error: s.error })}</p>{/if}
  {#if p}<p><Icono n={p.estado === 'arriba' ? 'ok' : p.estado === 'apagado' ? 'cerrar' : 'caido'} t={16} /> <b>{p.puerto}</b> <span class="tenue">{p.descripcion}</span></p>
    <p>{valor(p.estado)}{p.estado === 'arriba' ? `, ${num(p.mbps)} Mb/s` : ''}</p><p class="nums">{di('paneles.entraSale', { entra: bps(t?.entradaBps ?? p.entradaBps), sale: bps(t?.salidaBps ?? p.salidaBps) })}</p>{#if p.poe}<p class="tenue">PoE: {valorPoe(p.poe.estado)}{p.poe.watts ? `, ${num(p.poe.watts, 1)} W` : ''}</p>{/if}
  {:else}<p class="apunte"><Icono n="desconocido" t={16} /> {di('paneles.puertoNoExiste', { puerto })}</p>{/if}
{/snippet}</Cargar>

<style>p { margin: 0 0 0.25rem; display: flex; flex-wrap: wrap; align-items: center; gap: 0.2rem 0.5rem; font-size: 0.92rem; }</style>
