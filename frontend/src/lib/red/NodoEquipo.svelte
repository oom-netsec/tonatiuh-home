<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import { Handle, Position, type NodeProps } from '@xyflow/svelte';
  import type { E } from '#lib/api/cliente';
  import { direccionTexto } from '#lib/formato';
  import Icono from '#lib/componentes/Icono.svelte';
  import Estado from '#lib/componentes/Estado.svelte';
  let { data, selected, isConnectable }: NodeProps = $props();
  const d = $derived(data as { equipo: E['Equipo'] | null; estado: E['Equipo']['estado'] });
</script>

<div class="nodo {d.estado}" class:sel={selected}>
  <Icono n={d.equipo?.icono ?? 'equipo'} t={24} />
  <span class="txt"><b title={d.equipo?.nombre}>{d.equipo?.nombre ?? di('red.equipoBorrado')}</b><span class="mono">{direccionTexto(d.equipo?.interfaces ?? [])}</span></span>
  <Estado e={d.estado} texto={false} />
  {#each [Position.Top, Position.Right, Position.Bottom, Position.Left] as p (p)}<Handle type="source" position={p} id={p} {isConnectable} />{/each}
</div>

<style>
  .nodo { display: flex; align-items: center; gap: 0.75rem; width: 200px; height: 60px; padding: 0 0.9rem; border: 1px solid var(--filo-fuerte); border-radius: var(--corte); corner-shape: bevel; background: linear-gradient(180deg, #17161a, #0c0c0f); color: var(--metal); }
  .txt { flex: 1; min-width: 0; display: grid; line-height: 1.3; }
  b { display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; font-weight: 500; font-size: 13.5px; line-height: 1.18; color: var(--t1); } .mono { font-size: 11.5px; color: var(--t3); }
  .sel { border-color: var(--luz); box-shadow: 0 0 0 1px var(--luz); }
  .caido { border-color: var(--caido); } .aviso { border-color: var(--aviso); }
  .desconocido { border-style: dashed; }
</style>
