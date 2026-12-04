<script lang="ts">
  import Rejilla from '../../../src/lib/paneles/Rejilla.svelte';
  let piezas = $state.raw(['a:2:2', 'b:1:1', 'c:1:1', 'd:4:1', 'e:1:1'].map((x) => { const [id, w, h] = x.split(':'); return { id: id!, ancho: Number(w), alto: Number(h) }; })), editando = $state(true), cambios = $state(0);
  const textos = { mover: (n: string) => `Mover ${n}`, medir: (n: string) => `Tamaño de ${n}`, como: 'Flechas, el lugar; con Mayús, el tamaño; Supr la quita.', dice: (n: string, l: number, de: number, w: number, h: number) => `${n}, lugar ${l} de ${de}, ancho ${w}, alto ${h}`, quitada: (n: string) => `${n}, quitada` };
</script>

<Rejilla {piezas} {editando} {textos} nombre={(x) => `pieza ${x.id}`} alCambiar={(l) => { piezas = l; cambios++; }}>
  {#snippet pieza(x)}<button class="cosa">{x.id}</button>{/snippet}
</Rejilla>
<p id="orden">{piezas.map((x) => `${x.id}${x.ancho}${x.alto}`).join(' ')}</p><p id="cambios">{cambios}</p>
<button id="listo" onclick={() => (editando = !editando)}>Listo</button>
