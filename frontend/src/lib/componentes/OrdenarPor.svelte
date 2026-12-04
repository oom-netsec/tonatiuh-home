<script lang="ts" generics="T">
  // En fichas (teléfono) no se ve el encabezado de la tabla: aquí se elige la columna y el sentido (1.20).
  import { di } from '#lib/idioma/idioma.svelte';
  import type { Orden } from './orden.svelte';
  import { fichas } from './fichas.svelte';
  let { o }: { o: Orden<T> } = $props();
</script>

{#if fichas.current && Object.keys(o.nombres).length}
  <div class="ordenar-por">
    <label class="etiqueta">{di('comun.ordenarPor')}
      <select class="campo" value={o.col ?? ''} onchange={(e) => o.poner(e.currentTarget.value || null, o.dir)}>
        <option value="">{di('comun.sinOrden')}</option>
        {#each Object.entries(o.nombres) as [k, n] (k)}<option value={k}>{n}</option>{/each}
      </select>
    </label>
    <label class="etiqueta">{di('comun.sentido')}
      <select class="campo" value={o.dir} disabled={!o.col} onchange={(e) => o.poner(o.col, e.currentTarget.value === 'desc' ? 'desc' : 'asc')}>
        <option value="asc">{di('comun.ascendente')}</option><option value="desc">{di('comun.descendente')}</option>
      </select>
    </label>
  </div>
{/if}

<style>
  .ordenar-por { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 10rem), 1fr)); gap: 0.6rem 1rem; margin: 0 0 1rem; }
</style>
