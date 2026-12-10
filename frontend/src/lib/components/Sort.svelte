<script lang="ts" generics="T">
  // En fichas (teléfono) no se ve el encabezado de la tabla: aquí se elige la columna y el sentido.
  import { tr } from '#lib/language/language.svelte';
  import type { Order } from './order.svelte';
  import { tiles } from './tiles.svelte';
  let { or }: { or: Order<T> } = $props();
</script>

{#if tiles.current && Object.keys(or.names).length}
  <div class="sort">
    <label class="label">{tr('common.sort')}
      <select class="field" value={or.col ?? ''} onchange={(e) => or.set(e.currentTarget.value || null, or.dir)}>
        <option value="">{tr('common.unsorted')}</option>
        {#each Object.entries(or.names) as [k, n] (k)}<option value={k}>{n}</option>{/each}
      </select>
    </label>
    <label class="label">{tr('common.direction')}
      <select class="field" value={or.dir} disabled={!or.col} onchange={(e) => or.set(or.col, e.currentTarget.value === 'desc' ? 'desc' : 'asc')}>
        <option value="asc">{tr('common.ascending')}</option><option value="desc">{tr('common.descending')}</option>
      </select>
    </label>
  </div>
{/if}

<style>
  .sort { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 10rem), 1fr)); gap: 0.6rem 1rem; margin: 0 0 1rem; }
</style>
