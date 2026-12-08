<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import type { E } from '#lib/api/cliente';
  import { usarEquipos } from '#lib/estado/lecturas';
  import { vivo } from '#lib/estado/vivo.svelte';
  import { hace } from '#lib/formato';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Estado from '#lib/componentes/Estado.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  let { equipos, atender = false, enlaces = true }: { equipos?: string[]; atender?: boolean; enlaces?: boolean } = $props();
  const r = usarEquipos();
  const de = (e: E['Equipo']) => vivo.estados.get(e.id) ?? e.estado, PESO = { caido: 0, aviso: 1, desconocido: 2, ok: 3 } as Record<string, number>;
  const orden = (l: E['Equipo'][]) => [...l].sort((a, b) => (PESO[de(a)] ?? 2) - (PESO[de(b)] ?? 2));
  const lista = (l: E['Equipo'][]) => (atender ? orden(l.filter((e) => e.etapa === 'en_uso' && ['caido', 'aviso'].includes(de(e)))) : equipos?.length ? [...new Set(equipos)].map((id) => l.find((e) => e.id === id) ?? id) : orden(l.filter((e) => e.etapa === 'en_uso')));
</script>

<Cargar {r} forma="lineas" filas={3}>
  {#snippet children(l)}<ul>{#each lista(l) as e (typeof e === 'string' ? e : e.id)}
    {#if typeof e === 'string'}<li class="tenue"><Icono n="desconocido" t={15} /> {di('paneles.equipoNoExiste')}</li>
    {:else}<li><Estado e={de(e)} texto={false} />{#if enlaces}<a class="crece" href="/equipos/{e.id}">{e.nombre}</a>{:else}<span class="crece">{e.nombre}</span>{/if}{#if de(e) !== 'ok'}<span class="tenue">{hace(vivo.desdeDe(e))}</span>{/if}</li>{/if}
  {:else}<li class="tenue">{atender ? di('paneles.nadaPorAtender') : di('paneles.sinEquipos')}</li>{/each}</ul>{/snippet}
</Cargar>

<style>li { display: flex; align-items: center; gap: 0.6rem; min-height: 2rem; border-bottom: 1px solid var(--filo); font-size: 0.9rem; } a { text-decoration: none; } a:hover { color: var(--luz); } .crece { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; } .tenue { font-size: 0.8rem; white-space: nowrap; }</style>
