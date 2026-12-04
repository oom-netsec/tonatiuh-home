<script lang="ts">
  import CabOrden from '#lib/componentes/CabOrden.svelte';
  import OrdenarPor from '#lib/componentes/OrdenarPor.svelte';
  import { Orden } from '#lib/componentes/orden.svelte';
  import { di } from '#lib/idioma/idioma.svelte';
  import { api, pedir, type E } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  import { usarDiagrama } from '#lib/estado/lecturas';
  import { buscable, hace } from '#lib/formato';
  import { valor } from '#lib/idioma/valores';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  import Titulo from '#lib/componentes/Titulo.svelte';
  const r = usar('direcciones', () => pedir(api.GET('/red/direcciones')), 'inventario');
  let q = $state(''), filtro = $state<'todas' | 'libresFija' | 'libresModem' | 'usadas' | 'diferencias'>('usadas');
  const FILTROS = [['usadas', di('red.usadas')], ['todas', di('red.todas')], ['libresFija', di('red.filtroFija')], ['libresModem', di('red.filtroModem')], ['diferencias', di('red.diferencia')]] as const;
  const pasa = (d: E['Direccion']) => (filtro === 'todas' || (filtro === 'libresFija' ? libre(d) && !delModem(d) : filtro === 'libresModem' ? libre(d) && delModem(d) : filtro === 'usadas' ? !libre(d) : !!d.diferencia)) && (!elegidos.length || elegidos.includes(bloque(d))) && (!q || buscable(`${d.ip} ${d.nombre ?? ''} ${d.mac ?? ''} ${bloque(d)}`).includes(buscable(q)));
  // El bloque es el grupo en que está su tarjeta en el diagrama: los de la app anterior se importaron como grupos.
  const dia = usarDiagrama();
  const bloqueDe = $derived.by(() => { const g = new Map((dia.datos?.grupos ?? []).map((x) => [x.id, x.titulo])); return new Map((dia.datos?.nodos ?? []).flatMap((n) => (n.grupo && g.has(n.grupo) ? [[n.equipo, g.get(n.grupo)!] as const] : []))); });
  /** Con MAC no está libre aunque no tenga equipo (contrato 1.2) */
  const libre = (d: E['Direccion']) => d.modo === 'libre' && !d.mac;
  /** Desde aquí reparte el módem: lo libre de antes sirve para una IP fija; lo de después, no. */
  const delModem = (d: E['Direccion']) => num(d.ip) >= num(r.datos?.dhcpDesde ?? '');
  const libreDe = (d: E['Direccion']) => (delModem(d) ? di('red.libreModem') : di('red.libreFija'));
  const SIN = di('red.sinBloque');
  const bloque = (d: E['Direccion']) => (libre(d) ? '' : d.equipo ? (bloqueDe.get(d.equipo) ?? SIN) : di('red.sinIdentificar'));
  let elegidos = $state<string[]>([]);
  const num = (ip: string) => ip.split('.').reduce((a, b) => a * 256 + Number(b), 0);
  // 1.21: como las demás tablas (se recuerda, «sin orden», «Ordenar por» en teléfono). Sin orden, por IP; «Vista» empieza por lo más nuevo.
  const orden = new Orden<E['Direccion']>('direcciones', { ip: (d) => d.ip, nombre: (d) => d.nombre, bloque: (d) => bloque(d) || null, modo: (d) => d.modo, mac: (d) => d.mac, vista: (d) => (d.vista ? Date.parse(d.vista) : null) }, ['vista']);
  const porIp = (a: E['Direccion'], b: E['Direccion']) => num(a.ip) - num(b.ip);
  const fin = (ip: string) => ip.split('.').pop();
</script>

<Titulo titulo={di('red.direcciones')} />
<Cargar {r} forma="tabla">
  {#snippet children(d)}
    {@const bloques = [...new Set(d.direcciones.map(bloque).filter(Boolean))].sort((a, b) => a.localeCompare(b))}
    {@const zonas = [{ titulo: di('red.paraFija'), l: d.direcciones.filter((x) => !delModem(x)), modem: false }, { titulo: di('red.delModem'), l: d.direcciones.filter(delModem), modem: true }].map((z) => ({ ...z, libres: z.l.filter(libre).length }))}
    <p class="tenue">{di('red.red')} <span class="mono">{d.red}</span>. {di('red.totalesLibres', { fija: di('red.libresFija', { n: zonas[0]!.libres }), modem: di('red.libresModem', { n: zonas[1]!.libres }) })}</p>
    {#each zonas as z (z.modem)}{#if z.l.length}
      <section class="zona" class:modem={z.modem}>
        <h2>{z.titulo} <span class="tenue">{di('red.rango', { de: z.l[0]!.ip, a: `.${fin(z.l.at(-1)!.ip)}` })} · {z.modem ? di('red.libresModem', { n: z.libres }) : di('red.libresFija', { n: z.libres })}</span></h2>
        <div class="mapa" aria-hidden="true">
          {#each z.l as x, i (x.ip)}<span class={libre(x) ? 'libre' : x.modo === 'libre' ? 'dhcp' : x.modo} class:dif={x.diferencia} class:apagada={!!q && !pasa(x)} style:grid-column-start={i ? undefined : ((Number(fin(x.ip)) + 9) % 10) + 1} title="{x.ip} {x.nombre ?? (libre(x) ? libreDe(x) : di('red.sinIdentificar2'))}">{fin(x.ip)}</span>{/each}
        </div>
      </section>
    {/if}{/each}
    <p class="leyenda"><span><i class="fija"></i>{di('red.fija')}</span><span><i class="reserva"></i>{di('red.reserva')}</span><span><i class="dhcp"></i>{di('red.dhcp')}</span><span><i class="libre"></i>{di('red.filtroFija')}</span><span><i class="libre-m"></i>{di('red.filtroModem')}</span><span><i class="dif"></i>{di('red.diferencia')}</span></p>
    <div class="fila barra-f">
      <label class="crece buscador"><span class="solo-lector">{di('red.buscarDireccion')}</span><Icono n="buscar" t={18} /><input class="campo" bind:value={q} placeholder={di('red.ipNombreMac')} /></label>
      <div class="fila" role="group" aria-label={di('red.mostrar')}>{#each FILTROS as [k, t] (k)}<button class="boton chico" aria-pressed={filtro === k} onclick={() => (filtro = k)}>{t}</button>{/each}</div>
    </div>
    <div class="fila bloques" role="group" aria-label={di('red.bloque')}>{#each bloques as b (b)}<button class="boton chico" aria-pressed={elegidos.includes(b)} onclick={() => (elegidos = elegidos.includes(b) ? elegidos.filter((x) => x !== b) : [...elegidos, b])}>{b}</button>{/each}</div>
    <div class="tabla-caja"><OrdenarPor o={orden} /><table class="tabla fichas">
      <thead><tr><CabOrden o={orden} k="ip">IP</CabOrden><CabOrden o={orden} k="nombre">{di('red.equipo')}</CabOrden><CabOrden o={orden} k="bloque">{di('red.bloque')}</CabOrden><CabOrden o={orden} k="modo">{di('red.modo')}</CabOrden><CabOrden o={orden} k="mac">{di('red.mac')}</CabOrden><CabOrden o={orden} k="vista" clase="der">{di('red.vista')}</CabOrden></tr></thead>
      <tbody>
        {#each orden.ordenar(d.direcciones.filter(pasa).sort(porIp)) as x (x.ip)}
          <tr><td class="principal mono">{x.ip}</td><td data-e={di('red.equipo')}>{#if x.equipo}<a href="/equipos/{x.equipo}">{x.nombre}</a>{:else if libre(x)}<span class="muy-tenue">{libreDe(x)}</span>{:else}<a class="t-aviso" href="/red/expediente/{x.mac}">{di('red.sinIdentificar')}</a>{/if}{#if x.diferencia}<span class="t-aviso dif-t"><Icono n="aviso" t={14} /> {x.diferencia}</span>{/if}</td><td data-e={di('red.bloque')}>{bloque(x) || '—'}</td><td data-e={di('red.modo')}>{x.modo === 'libre' ? '—' : x.modo === 'dhcp' ? 'DHCP' : valor(x.modo)}</td><td data-e={di('red.mac')} class="mono tenue">{x.mac ?? '—'}</td><td data-e={di('red.vista')} class="der">{x.vista ? hace(x.vista) : '—'}</td></tr>
        {:else}<tr><td colspan="6" class="tenue">{di('red.ningunaDireccionCoincide')}</td></tr>{/each}
      </tbody>
    </table></div>
  {/snippet}
</Cargar>

<style>
  .zona { margin: 1.6rem 0; } .zona h2 { margin-bottom: 0.8rem; } .zona h2 span { font: 400 0.9rem var(--texto-f); margin-left: 0.6rem; } .modem { padding-top: 1.6rem; border-top: 1px solid var(--hondo); }
  /* de diez en diez: cada columna es la misma terminación y la vista no se pierde entre 254 */
  .mapa { display: grid; grid-template-columns: repeat(40, minmax(0, 1fr)); gap: 3px; }
  .mapa span { display: grid; place-items: center; aspect-ratio: 1.15; font: 400 0.74rem var(--titulos); color: var(--t2); border: 1px solid var(--filo-fuerte); min-width: 0; } .modem .libre { color: var(--t3); border-style: dotted; border-color: var(--filo-fuerte); }
  .mapa .fija { background: var(--metal); color: #14100a; border-color: var(--luz); } .mapa .reserva { background: #5b471b; color: var(--luz); border-color: var(--hondo); } .mapa .dhcp { background: #221d13; color: var(--t1); border-color: var(--brasa); } .mapa .dif { background: var(--aviso); color: #14100a; border-color: var(--aviso); }
  :global([data-tema='marfil']) .mapa .reserva:not(.dif) { background: #5e5c58; } :global([data-tema='marfil']) .mapa .dhcp:not(.dif) { background: #26262a; }
  .mapa span.apagada { background: none; border-color: var(--filo); color: var(--t3); }
  .leyenda { display: flex; flex-wrap: wrap; gap: 0.4rem 1.6rem; font-size: 0.82rem; color: var(--t2); } .leyenda span { display: inline-flex; align-items: center; gap: 0.5rem; } .leyenda i { width: 0.8rem; height: 0.8rem; border: 1px solid var(--filo-fuerte); } .leyenda .fija { background: var(--metal); } .leyenda .reserva { background: #5b471b; } .leyenda .dhcp { background: #221d13; } .leyenda .dif { background: var(--aviso); }
  :global([data-tema='marfil']) .leyenda .reserva { background: #5e5c58; } :global([data-tema='marfil']) .leyenda .dhcp { background: #26262a; }
  .barra-f { margin: 2rem 0 1.4rem; } .buscador { position: relative; min-width: 14rem; } .buscador :global(svg) { position: absolute; left: 0.9rem; top: 0.85rem; color: var(--t3); } .buscador .campo { padding-left: 2.6rem; }
  .bloques { gap: 0.4rem; margin-bottom: 1.4rem; } .orden { display: inline-flex; align-items: center; gap: 0.3rem; min-height: 2rem; padding: 0; border: 0; background: none; color: inherit; font: inherit; cursor: pointer; } .orden:hover { color: var(--luz); }
  .dif-t { display: inline-flex; align-items: center; gap: 0.4rem; margin-left: 1rem; font-size: 0.84rem; }
  .leyenda .libre-m { border-style: dotted; }
  @media (max-width: 1280px) { .mapa { grid-template-columns: repeat(20, minmax(0, 1fr)); } .mapa span { aspect-ratio: 1.5; font-size: 0.82rem; } } @media (max-width: 560px) { .mapa { grid-template-columns: repeat(10, minmax(0, 1fr)); } .mapa span { aspect-ratio: 1.2; } .zona h2 span { display: block; margin: 0.2rem 0 0; } }
</style>
