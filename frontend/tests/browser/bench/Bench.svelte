<script lang="ts">
  import Grid from '../../../src/lib/panels/Grid.svelte';
  let pieces = $state.raw(['a:2:2', 'b:1:1', 'c:1:1', 'd:4:1', 'e:1:1'].map((x) => { const [id, w, h] = x.split(':'); return { id: id!, width: Number(w), height: Number(h) }; })), editing = $state(true), changes = $state(0);
  const texts = { move: (n: string) => `Mover ${n}`, measure: (n: string) => `Tamaño de ${n}`, how: 'Flechas, el lugar; con Mayús, el tamaño; Supr la quita.', says: (n: string, l: number, de: number, w: number, h: number) => `${n}, lugar ${l} de ${de}, ancho ${w}, alto ${h}`, removed: (n: string) => `${n}, quitada` };
</script>

<Grid {pieces} {editing} {texts} name={(x) => `pieza ${x.id}`} onChange={(l) => { pieces = l; changes++; }}>
  {#snippet piece(x)}<button class="cosa">{x.id}</button>{/snippet}
</Grid>
<p id="orden">{pieces.map((x) => `${x.id}${x.width}${x.height}`).join(' ')}</p><p id="cambios">{changes}</p>
<button id="listo" onclick={() => (editing = !editing)}>Listo</button>
