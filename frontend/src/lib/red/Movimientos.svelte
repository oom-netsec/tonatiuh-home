<script lang="ts">
  // Lo que pasó en la red, con «Ver más». `objeto`: un equipo, una MAC o un puerto. Lo que llega en vivo se suma; si se pierde el hilo, se vuelve a pedir.
  import { di } from '#lib/idioma/idioma.svelte';
  import { untrack } from 'svelte';
  import { api, pedir, type E } from '#lib/api/cliente';
  import { Paginas } from '#lib/estado/paginas.svelte';
  import { vivo } from '#lib/estado/vivo.svelte';
  import { momento } from '#lib/formato';
  import { ligaDe, que } from './eventos';
  let { objeto, limite = 40, vacio = di('red.sinMovimientosRecientes') }: { objeto?: string; limite?: number; vacio?: string } = $props();
  const o = untrack(() => objeto), n = untrack(() => limite);
  const p = new Paginas<E['EventoRed']>((cursor) => pedir(api.GET('/red/eventos', { params: { query: { limite: n, cursor, objeto: o } } })));
  const clave = (e: E['EventoRed']) => `${e.cuando} ${e.tipo} ${e.objeto}`;
  const suyo = (v: E['EventoRed']) => !o || v.objeto === o || v.equipo === o;
  let nuevos = $state.raw(vivo.recientes.filter(suyo));
  const llega = (v: E['EventoRed']) => { if (!suyo(v)) return; nuevos = [v, ...nuevos]; if (nuevos.length % 400 === 0) void p.empezar().then(() => { if (!p.error) nuevos = nuevos.slice(0, 30); }); }; // abierta días: lo viejo se deja al servidor
  $effect(() => { void vivo.perdidas; void untrack(p.empezar); });
  $effect(() => { const no = [vivo.al('wifi', llega), vivo.al('puerto', llega)]; return () => no.forEach((f) => f()); });
  const eventos = $derived.by(() => { const ya = new Set(p.datos.map(clave)); return p.listo ? [...nuevos.filter((v) => !ya.has(clave(v))), ...p.datos].sort((a, b) => new Date(b.cuando).getTime() - new Date(a.cuando).getTime()) : []; });
</script>

<ul class="movs">
  {#each eventos as e, i (clave(e) + i)}{@const a = o ? null : ligaDe(e)}<li><time class="nums" datetime={e.cuando}>{momento(e.cuando)}</time><span>{#if !o}{#if a}<a href={a}>{e.nombre ?? e.objeto}</a>{:else}{e.nombre ?? e.objeto}{/if}{/if}{`${o ? '' : ' '}${que(e)}`}</span></li>{/each}
</ul>
{#if p.error}<p class="t-aviso" role="alert">{p.error}. <button class="enlace" onclick={p.listo ? p.mas : p.empezar}>{di('red.reintentar')}</button></p>
{:else if !p.listo}<p class="vacio">{di('red.leyendo')}</p>
{:else if !eventos.length}<p class="vacio">{vacio}</p>
{:else if p.siguiente}<button class="boton chico mas" disabled={p.cargando} onclick={p.mas}>{p.cargando ? di('red.leyendo') : di('red.verMas')}</button>{/if}

<style>
  .movs li { display: grid; grid-template-columns: 6.6rem 1fr; gap: 1rem; padding: 0.6rem 0; border-bottom: 1px solid var(--filo); font-size: 0.9rem; } time { color: var(--t3); } .mas { margin-top: 1.2rem; }
</style>
