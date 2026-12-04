<script lang="ts">
  import { di, idioma } from '#lib/idioma/idioma.svelte';
  import { api, bajar, pedir } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  import { usarEquipos } from '#lib/estado/lecturas';
  import { ui } from '#lib/estado/ui.svelte';
  import { num } from '#lib/formato';
  import { PISOS } from '#lib/casa/iso';
  import Anillos from '#lib/casa/Anillos.svelte';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Dialogo from '#lib/componentes/Dialogo.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  import Titulo from '#lib/componentes/Titulo.svelte';
  const r = usar('mapa', () => pedir(api.GET('/red/wifi/mapa')), 'wifi'), eq = usarEquipos();
  let exporta = $state(false), conEquipos = $state(true);
  const q = $derived(`?${new URLSearchParams({ ...(conEquipos ? {} : { equipos: 'false' }), idioma: idioma.actual })}`);
  const sale = (ruta: string, nombre: string) => { exporta = false; void ui.intentar(() => bajar(`${ruta}${q}`, nombre)); };
  let piso = $state((PISOS[0]?.id ?? ''));
  const FUENTE = { propia: di('red.calibradoSusEquiposFijos'), casa: di('red.calibradoFijosTodaCasa'), tipica: di('red.sinCalibrarValoresTipicos') } as const;
  const nombre = (id: string | null, mac: string) => eq.datos?.find((e) => e.id === id)?.nombre ?? mac.slice(-8);
</script>

<Titulo titulo={di('red.distancia')} nota={di('red.distanciaPuntoAccesoEsta')}>
  {#snippet acciones()}<button class="boton" onclick={() => (exporta = true)}><Icono n="bajar" t={18} /> {di('red.exportarPlano')}</button>{/snippet}
</Titulo>
<div class="fila pisos" role="group" aria-label={di('red.piso')}>{#each PISOS as p (p.id)}<button class="boton chico" aria-pressed={piso === p.id} onclick={() => (piso = p.id)}>{p.titulo}</button>{/each}</div>
<Cargar {r} forma="mapa">
  {#snippet children(d)}
    {@const aqui = d.aps.filter((a) => a.lugar.piso === piso)}
    {@const anillos = d.anillos.filter((x) => aqui.some((a) => a.ap === x.ap))}
    <Anillos {piso} aps={d.aps} anillos={d.anillos} equipos={eq.datos ?? []} />
    <div class="dos">
      <section><h2>{di('red.puntosEstePiso')}</h2>
        <ul>{#each aqui as a (a.ap)}<li><b>{a.ap}</b><span class="tenue">{di('red.dbmMetroN', { FUENTE: FUENTE[a.fuente], p0: num(a.p0), v3: num(a.n, 1) })}</span></li>{:else}<li class="tenue">{di('red.hayPuntosAccesoEste')}</li>{/each}</ul>
      </section>
      <section><h2>{di('red.equipos')}</h2>
        <ul>{#each [...anillos].sort((a, b) => a.dCm - b.dCm) as x (x.mac)}<li><span class="crece">{nombre(x.equipo, x.mac)}</span><span class="tenue">{x.ap}</span><span class="nums">{num(x.dCm / 100, 1)} m</span><span class="nums muy-tenue">{x.realCm != null ? di('red.realM', { m: num(x.realCm / 100, 1) }) : di('red.deAM', { min: num(x.dMinCm / 100, 1), max: num(x.dMaxCm / 100, 1) })}</span></li>{:else}<li class="tenue">{di('red.nadieConectadoPuntosEste')}</li>{/each}</ul>
      </section>
    </div>
  {/snippet}
</Cargar>

<Dialogo bind:abierto={exporta} titulo={di('red.exportarPlano')}>
  <label class="casilla"><input type="checkbox" bind:checked={conEquipos} /> {di('red.equipos2')}</label>
  <p class="tenue">{di('red.saleSvgMedidasListo')}</p>
  <div class="fila"><button class="boton principal" onclick={() => sale('/casa/planos', 'planos.svg')}>{di('red.casaHoja')}</button>{#each PISOS as p (p.id)}<button class="boton" onclick={() => sale(`/casa/planos/${p.id}`, `plano-${p.id}.svg`)}>{p.titulo}</button>{/each}</div>
</Dialogo>

<style>
  .pisos { margin-bottom: 1.4rem; }
  .dos { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 26rem), 1fr)); gap: 2rem clamp(2rem, 5vw, 5rem); margin-top: 2.4rem; } h2 { margin-bottom: 0.7rem; }
  li .crece { min-width: 7rem; } li { display: flex; flex-wrap: wrap; gap: 0.2rem 1.2rem; padding: 0.6rem 0; border-bottom: 1px solid var(--filo); font-size: 0.92rem; } .nums { min-width: 4.2rem; text-align: right; } li .muy-tenue { min-width: 8rem; }
</style>
