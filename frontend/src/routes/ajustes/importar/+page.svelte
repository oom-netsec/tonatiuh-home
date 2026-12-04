<script lang="ts">
  // Exportar e importar (contrato 1.15). Importar va en dos pasos: el simulacro no cambia nada; aplicar pide el PIN y la huella del simulacro.
  import { tick } from 'svelte';
  import { di } from '#lib/idioma/idioma.svelte';
  import { api, bajar, Falla, pedir, type E } from '#lib/api/cliente';
  import { sesion } from '#lib/estado/sesion.svelte';
  import { ui } from '#lib/estado/ui.svelte';
  import { fecha } from '#lib/formato';
  import { ACCION } from '#lib/estado/curso.svelte';
  import { diceCuando } from '#lib/red/programados';
  import { enPuerto } from '#lib/red/switches';
  import { usarSwitches } from '#lib/estado/lecturas';
  import Icono from '#lib/componentes/Icono.svelte';
  import Titulo from '#lib/componentes/Titulo.svelte';

  const sws = usarSwitches(); // la programada dice de qué switch es: con dos, Gi0/9 no basta
  let archivo = $state.raw<E['ArchivoImportado'] | null>(null);
  let s = $state.raw<E['SimulacroImportacion'] | null>(null);
  let hecho = $state.raw<E['ImportacionHecha'] | null>(null);
  let mal = $state(''), simulando = $state(false), resultado = $state<HTMLElement>();
  const OBJ: Record<E['CambioImportado']['objeto'], string> = $derived({ red: di('ajustes.obj_red'), equipo: di('ajustes.obj_equipo'), enlace: di('ajustes.obj_enlace'), diagrama: di('ajustes.obj_diagrama'), piso: di('ajustes.obj_piso'), maqueta: di('ajustes.obj_maqueta'), programada: di('ajustes.obj_programada'), silencio: di('ajustes.obj_silencio') });
  const listas = $derived(s ? ([
    ['agrega', di('ajustes.agrega', { n: s.agrega.length }), s.agrega],
    ['cambia', di('ajustes.cambia', { n: s.cambia.length }), s.cambia],
    ['quita', di('ajustes.quita', { n: s.quita.length }), s.quita],
    ['conflictos', di('ajustes.conflictos', { n: s.conflictos.length }), s.conflictos],
  ] as const).filter(([, , l]) => l.length) : []);

  const exportar = () => ui.intentar(() => bajar('/ajustes/exportar', `tonatiuh-${new Date().toISOString().slice(0, 10)}.json`));

  async function elegir(ev: Event) {
    const inp = ev.currentTarget as HTMLInputElement, f = inp.files?.[0];
    inp.value = '';
    if (!f) return;
    s = null; hecho = null; archivo = null; mal = '';
    if (f.size > 8 * 1048576) { mal = di('ajustes.archivoPasa8Mb'); return; }
    let a: E['ArchivoImportado'];
    try { a = JSON.parse(await f.text()); } catch { mal = di('ajustes.noEsExportacion'); return; }
    if (!a || typeof a !== 'object' || typeof a.formato !== 'number') { mal = di('ajustes.noEsExportacion'); return; }
    if (await simular(a, false)) archivo = a;
  }

  /** Con o sin programadas: cambia lo que haría y la huella, así que se vuelve a simular. */
  async function simular(a: E['ArchivoImportado'], con: boolean) {
    simulando = true; mal = '';
    try { s = await pedir(api.POST('/ajustes/importar/simulacro', { params: { query: con ? { programadas: true } : {} }, body: a })); return true; } catch (x) { if (x instanceof Falla) mal = x.message; else ui.fallo(x); return false; } finally { simulando = false; }
  }

  function importar() {
    const x = s!, a = archivo!;
    ui.pin = { titulo: di('ajustes.importarEste'), texto: di('ajustes.importarTexto', { a: x.agrega.length, c: x.cambia.length, q: x.quita.length }), boton: di('ajustes.importar'), peligro: x.quita.length > 0,
      hacer: async (pin) => {
        try { hecho = await pedir(api.POST('/ajustes/importar', { params: { header: { 'X-Pin': pin } }, body: { huella: x.huella, archivo: a, programadas: x.conProgramadas } })); } catch (f) {
          if (!(f instanceof Falla && f.codigo === 'cambio')) throw f;
          ui.pin = null; // reintentar con la misma huella volvería a fallar: se simula otra vez, con la misma bandera
          if (await simular(a, x.conProgramadas)) mal = di('ajustes.cambioResimulado');
          return;
        }
        s = null; archivo = null; ui.pin = null; // cerrarlo aquí: si no, el diálogo devuelve el foco a quien lo abrió, que ya no está
        await tick(); resultado?.focus();
      } };
  }
</script>

<Titulo titulo={di('comun.exportarImportar')} />
{#if !sesion.puede('exportar')}<p class="tenue">{di('ajustes.soloAdminImporta')}</p>
{:else}
  <div class="dos">
    <section aria-labelledby="h-exportar">
      <h2 id="h-exportar">{di('ajustes.exportar')}</h2>
      <p>{di('ajustes.exportarNota')}</p>
      <button class="boton" onclick={exportar}><Icono n="bajar" t={18} /> {di('ajustes.exportar')}</button>
    </section>
    <section aria-labelledby="h-importar">
      <h2 id="h-importar">{di('ajustes.importar')}</h2>
      <p>{di('ajustes.importarNota')}</p>
      <label class="boton subir"><Icono n="subir" t={18} /> {di('ajustes.elegirArchivo')}<input class="solo-lector" type="file" accept="application/json,.json" disabled={simulando} onchange={elegir} /></label>
      <p role="alert" class="mal">{mal}</p>
      <div role="status" class="hecho" tabindex="-1" bind:this={resultado}>{#if hecho}<p>{di('ajustes.importado', { a: hecho.agregados, c: hecho.cambiados, q: hecho.quitados, p: hecho.programadas, antes: hecho.antes })}</p>{#each hecho.avisos ?? [] as x, i (i)}<p class="aviso">{x.mensaje}{#if (x.textos as Record<string, { clave: string }> | undefined)?.mensaje?.clave === 'importar.aviso.por_confirmar'} <a href="/red/programados">{di('ajustes.irProgramadas')}</a>{/if}</p>{/each}{/if}</div>
    </section>
  </div>
  {#if s}
    <section class="simulacro" aria-labelledby="h-sim">
      <h2 id="h-sim">{di('ajustes.loQueHaria')}</h2>
      <p class="tenue">{di('ajustes.exportadoPor', { quien: s.desde.quien, fecha: fecha(s.desde.exportado), version: s.desde.version })}</p>
      {#if !listas.length}<p>{di('ajustes.noCambiaNada')}</p>{/if}
      <div class="listas">
        {#each listas as [k, titulo, l] (k)}
          <div class={k}>
            <h3 id="sim-{k}">{titulo}</h3>
            <ul aria-labelledby="sim-{k}">
              {#each l as x, i (i)}<li><span class="obj">{OBJ[x.objeto]}</span> {#if x.programada}{@const p = x.programada}<b>{ACCION[p.accion as keyof typeof ACCION] ?? p.accion} · {enPuerto(p.puerto, sws.datos?.find((w) => w.clave === p.switch)?.nombre ?? p.switch)}{p.valor ? `: ${p.valor}` : ''}</b> <span class="chip">{p.entra === 'activa' ? di('ajustes.entraActiva') : di('ajustes.entraPorConfirmar')}</span><br /><span class="tenue">{diceCuando(p.cuando, p.zona)}</span>{#if p.aviso}<br /><span class="aviso">{p.aviso}</span>{/if}{:else}<b>{x.nombre}</b>{/if}{#if k === 'cambia'} <span class="mono tenue">{x.campos.join(', ')}</span>{/if}{#if x.mensaje}<br />{x.mensaje}{/if}</li>{/each}
            </ul>
            {#if k === 'quita'}<p class="tenue">{di('ajustes.quitaNota')}</p>{/if}
          </div>
        {/each}
      </div>
      {#if s.avisos.length}<h3 id="sim-avisos">{di('ajustes.avisos')}</h3><ul aria-labelledby="sim-avisos">{#each s.avisos as x, i (i)}<li>{x.mensaje}</li>{/each}</ul>{/if}
      {#if s.programadas}
        <label class="casilla"><input type="checkbox" checked={s.conProgramadas} disabled={simulando} onchange={async (ev) => { const c = ev.currentTarget; if (!(await simular(archivo!, c.checked))) c.checked = s!.conProgramadas; }} /> {di('ajustes.traerProgramadas', { n: s.programadas })}</label>
        <p class="tenue">{di('ajustes.programadasNota')}</p>
      {/if}
      {#if s.conflictos.length}<p class="mal" id="sim-no">{di('ajustes.conConflictos')}</p>{/if}
      <button class="boton principal" disabled={s.conflictos.length > 0 || simulando} aria-describedby={s.conflictos.length ? 'sim-no' : undefined} onclick={importar}>{simulando ? di('ajustes.simulando') : di('ajustes.importar')}</button>
    </section>
  {/if}
{/if}

<style>
  .dos { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 24rem), 1fr)); gap: 2rem clamp(2rem, 5vw, 5rem); max-width: 72rem; margin-bottom: 2.4rem; }
  section > p { margin-bottom: 1.2rem; } h2 { margin-bottom: 0.8rem; } .subir { position: relative; } .subir:focus-within { outline: 2px solid var(--luz); outline-offset: 3px; }
  .mal { color: var(--caido); margin-top: 1rem; } .mal:empty { margin: 0; } .hecho .aviso { margin-top: 0.6rem; color: var(--aviso); } .hecho:empty { margin: 0; padding: 0; border: 0; } .hecho { margin-top: 1rem; padding: 1rem 1.2rem; border-left: 2px solid var(--metal); background: var(--velo); }
  .simulacro { max-width: 72rem; padding-top: 1.6rem; border-top: 1px solid var(--filo); }
  .listas { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 20rem), 1fr)); gap: 1.4rem 2.4rem; margin: 1.2rem 0; }
  h3 { font-size: 1rem; margin: 0 0 0.6rem; } ul { margin: 0 0 0.8rem; padding: 0; list-style: none; display: grid; gap: 0.5rem; } li { overflow-wrap: anywhere; }
  .conflictos h3, .conflictos li { color: var(--caido); } li .aviso { color: var(--aviso); }
  .obj { display: inline-block; min-width: 5.5rem; color: var(--t2); font-size: 0.82rem; text-transform: uppercase; letter-spacing: 0.04em; }
  .casilla { display: flex; gap: 0.6rem; align-items: center; margin-top: 1.2rem; } .casilla + p { margin: 0.3rem 0 1.2rem 1.9rem; }
  .simulacro > .boton { margin-top: 1rem; }
</style>
