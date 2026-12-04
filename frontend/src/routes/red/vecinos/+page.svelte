<script lang="ts">
  import CabOrden from '#lib/componentes/CabOrden.svelte';
  import OrdenarPor from '#lib/componentes/OrdenarPor.svelte';
  import { Orden } from '#lib/componentes/orden.svelte';
  import { di } from '#lib/idioma/idioma.svelte';
  import { api, pedir, type E } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  import { hace, num } from '#lib/formato';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Titulo from '#lib/componentes/Titulo.svelte';
  const r = usar('vecinos', () => pedir(api.GET('/red/wifi/vecinos')), 'wifi');
  const orden = new Orden<E['Vecino']>('vecinos', { red: (v) => v.ssid, banda: (v) => v.banda, canal: (v) => v.canal, senal: (v) => v.rssi, oye: (v) => v.ap, mac: (v) => v.mac }); // 1.20
</script>

<Titulo titulo={di('red.vecinos')} nota={di('red.redesOyenDesdePuntos')} />
<Cargar {r}>
  {#snippet children(d)}
    {@const max = Math.max(1, ...d.canales.map((c) => c.redes))}
    <section class="canales">
      <div class="cabeza"><h2>{di('red.redesCanal')}</h2><p>{di('red.leido', { leido: hace(d.leido) })}</p></div>
      <div class="barras">
        {#each d.canales as c (c.banda + c.canal)}
          <div class="barra"><span class="palo"><i data-crece="y" style:transform="scaleY({c.redes / max})"></i><span class="cifra val" style:bottom="{(c.redes / max) * 100}%">{c.redes}</span></span><b class="cifra">{c.canal}</b><span class="tenue">{c.banda}</span><span class="muy-tenue">{di('red.hastaDbm', { masFuerte: c.masFuerte })}</span></div>
        {:else}<p class="vacio">{di('red.oyeNadie')}</p>{/each}
      </div>
    </section>
    <section>
      <div class="cabeza"><h2>{di('red.canalSugerido')}</h2><p>{di('red.soloLeeControladorToca')}</p></div>
      <ul class="sug">
        {#each d.sugerencias as s (s.ap + s.canal)}
          <li><h3>{s.ap}</h3><p>{#if s.sugerido}{di('red.esta2', { canal: s.canal })} <b class="oro">{s.sugerido}</b> {di('red.tieneMenosRuido')}{:else}{di('red.canalMejorCasi', { canal: s.canal })}{/if}</p>
            <p class="carga">{#each Object.entries(s.carga) as [c, n] (c)}<span class:este={Number(c) === s.canal}>{di('red.canal', { c, v2: num(n) })}</span>{/each}</p></li>
        {/each}
      </ul>
    </section>
    <section>
      <div class="cabeza"><h2>{di('red.oye')}</h2><p>{di('red.redes', { n: d.vecinos.length })}</p></div>
      <div class="tabla-caja"><OrdenarPor o={orden} /><table class="tabla fichas">
        <thead><tr><CabOrden o={orden} k="red">{di('red.red')}</CabOrden><CabOrden o={orden} k="banda">{di('red.banda')}</CabOrden><CabOrden o={orden} k="canal" clase="der">{di('red.canal2')}</CabOrden><CabOrden o={orden} k="senal" clase="der">{di('red.senal')}</CabOrden><CabOrden o={orden} k="oye">{di('red.oyeDesde')}</CabOrden><CabOrden o={orden} k="mac">{di('red.mac')}</CabOrden></tr></thead>
        <tbody>{#each orden.ordenar([...d.vecinos].sort((a, b) => b.rssi - a.rssi)) as v (v.mac + v.ap)}<tr><td class="principal">{v.ssid || di('red.oculta')}{#if v.propio}<span class="chip">{v.propio}</span>{/if}</td><td data-e={di('red.banda')}>{v.banda}</td><td data-e={di('red.canal2')} class="der nums">{v.canal}</td><td data-e={di('red.senal')} class="der nums">{di('red.dbm', { rssi: v.rssi })}</td><td data-e={di('red.oyeDesde')}>{v.ap}</td><td data-e={di('red.mac')} class="mono tenue">{v.mac}</td></tr>{/each}</tbody>
      </table></div>
    </section>
  {/snippet}
</Cargar>

<style>
  section { margin-bottom: 3.4rem; }
  .barras { display: flex; gap: clamp(1rem, 3vw, 3rem); align-items: flex-end; overflow-x: auto; padding: 0.5rem 0; }
  .barra { display: grid; justify-items: center; gap: 0.15rem; font-size: 0.8rem; white-space: nowrap; min-width: 4.6rem; } .barra b { font-weight: 400; font-size: 1.15rem; margin-top: 0.4rem; } .val { position: absolute; left: 50%; translate: -50% 0; padding-bottom: 0.3rem; font-size: 1rem; color: var(--t2); }
  .palo { position: relative; display: block; margin-top: 1.8rem; width: 1.5rem; height: 9rem; border-bottom: 1px solid var(--filo-fuerte); } .palo i { display: block; height: 100%; background: linear-gradient(180deg, var(--metal), var(--hondo)); transform-origin: bottom; }
  .sug { display: grid; grid-template-columns: repeat(auto-fit, minmax(17rem, 1fr)); gap: 1rem 3rem; } .sug li { padding: 1rem 0; border-top: 1px solid var(--filo-fuerte); } .sug h3 { margin-bottom: 0.4rem; } .sug p { margin: 0 0 0.4rem; }
  .carga { display: flex; gap: 1.2rem; font-size: 0.85rem; color: var(--t3); } .este { color: var(--t1); }
  .tabla .chip { margin-left: 0.8rem; }
</style>
