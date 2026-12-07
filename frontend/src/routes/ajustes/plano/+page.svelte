<script lang="ts">
  // «Pared» con el plano de cada casa (contrato 0.2): por piso, su fondo (debajo de los cuartos) y sus equipos, que el admin pone y arrastra. Lector y pared solo ven.
  import { di } from '#lib/idioma/idioma.svelte';
  import { api, Falla, pedir, type E } from '#lib/api/cliente';
  import { refrescar } from '#lib/estado/recurso.svelte';
  import { usarEquipos, usarPisos } from '#lib/estado/lecturas';
  import { sesion } from '#lib/estado/sesion.svelte';
  import { ui } from '#lib/estado/ui.svelte';
  import { laCasa } from '#lib/casa/maqueta.svelte';
  import { casa } from '#lib/casa/iso';
  import Plano from '#lib/casa/Plano.svelte';
  import { deCasa, enPlano } from '#lib/casa/plano';
  import Icono from '#lib/componentes/Icono.svelte';
  import Titulo from '#lib/componentes/Titulo.svelte';

  const TOPE = 2 * 1024 * 1024, TIPOS = ['image/png', 'image/jpeg', 'image/svg+xml'];
  const edita = sesion.puede('moverEquipo'), sube = sesion.puede('ponerFondoPiso'), importa = sesion.puede('importarPisos');
  const rP = usarPisos(), rE = usarEquipos();
  let vuelta = $state(0), piso = $state(casa.pisos[0]?.id ?? ''), error = $state(''), ocupado = $state(false);
  const pisos = $derived((void vuelta, casa.pisos.map((p) => ({ id: p.id, titulo: p.titulo }))));
  const fondo = $derived(rP.datos?.find((p) => p.id === piso)?.fondo ?? null);
  // Lo que se arrastra se ve al momento; se guarda al soltar (o tras una pausa con el teclado).
  let movidos = $state<Record<string, E['Lugar']>>({}), poniendo = $state<string | null>(null);
  const lugarDe = (e: E['Equipo']) => movidos[e.id] ?? e.lugar;
  const enPiso = $derived((rE.datos ?? []).filter((e) => e.etapa !== 'retirado' && lugarDe(e)?.piso === piso));
  const sinLugar = $derived((rE.datos ?? []).filter((e) => e.etapa !== 'retirado' && !lugarDe(e)));
  const red = (v: number, max: number) => Math.round(Math.max(0, Math.min(max, v)) / 5) * 5;

  const falla = (f: unknown) => (error = f instanceof Falla ? f.message : di('ajustes.algoFallo'));
  async function guardar(e: E['Equipo'], l: E['Lugar']) {
    try { await pedir(api.PUT('/equipos/{equipo}/lugar', { params: { path: { equipo: e.id } }, body: l })); refrescar('inventario'); } catch (f) { falla(f); delete movidos[e.id]; }
  }
  const esperas = new Map<string, ReturnType<typeof setTimeout>>();
  function mover(e: E['Equipo'], x: number, y: number, espera: number) {
    const l = { angulo: null, etiqueta: null, ...lugarDe(e), piso, x: red(x, casa.ancho), y: red(y, casa.fondo) };
    movidos[e.id] = l;
    clearTimeout(esperas.get(e.id));
    esperas.set(e.id, setTimeout(() => { esperas.delete(e.id); void guardar(e, l); }, espera));
  }
  /** Del punto de la pantalla a la casa, en cm. */
  function aCasa(ev: PointerEvent | MouseEvent) {
    const svg = (ev.currentTarget as Element).closest('.editor')?.querySelector('svg'), m = svg?.getScreenCTM()?.inverse();
    if (!m) return null;
    const p = new DOMPoint(ev.clientX, ev.clientY).matrixTransform(m);
    return deCasa(p.x, p.y);
  }
  let arrastra: E['Equipo'] | null = null;
  function baja(ev: PointerEvent, e: E['Equipo']) { if (!edita) return; arrastra = e; (ev.currentTarget as Element).setPointerCapture(ev.pointerId); ev.preventDefault(); }
  function anda(ev: PointerEvent) { if (!arrastra) return; const c = aCasa(ev); if (c) { movidos[arrastra.id] = { angulo: null, etiqueta: null, ...lugarDe(arrastra), piso, x: red(c.x, casa.ancho), y: red(c.y, casa.fondo) }; } }
  function suelta(ev: PointerEvent) { if (!arrastra) return; const e = arrastra; arrastra = null; const c = aCasa(ev); if (c) mover(e, c.x, c.y, 250); }
  function tecla(ev: KeyboardEvent, e: E['Equipo']) {
    const l = lugarDe(e), d = ev.shiftKey ? 50 : 10;
    if (!edita || !l) return;
    // En la pantalla la calle va a la izquierda: ← acerca a la calle (más y), ↑ va al muro exterior (menos x).
    const paso = ({ ArrowLeft: [0, d], ArrowRight: [0, -d], ArrowUp: [-d, 0], ArrowDown: [d, 0] } as Record<string, number[]>)[ev.key];
    if (!paso) return;
    ev.preventDefault();
    mover(e, l.x + paso[0]!, l.y + paso[1]!, 700);
  }
  function toca(ev: MouseEvent) {
    const e = (rE.datos ?? []).find((x) => x.id === poniendo);
    if (!e) return;
    const c = aCasa(ev);
    poniendo = null;
    if (c) mover(e, c.x, c.y, 0);
  }

  async function subir(ev: Event) {
    const i = ev.currentTarget as HTMLInputElement, a = i.files?.[0];
    i.value = '';
    error = '';
    if (!a) return;
    if (!TIPOS.includes(a.type)) return void (error = di('ajustes.fondoTipo'));
    if (a.size > TOPE) return void (error = di('ajustes.fondoGrande'));
    ocupado = true;
    try {
      await pedir(api.PUT('/casa/pisos/{piso}/fondo', { params: { path: { piso } }, body: a as unknown as string, bodySerializer: (b: unknown) => b as Blob, headers: { 'content-type': 'application/octet-stream' } }));
      refrescar('casa');
      ui.avisar(di('ajustes.fondoPuesto'));
    } catch (f) { falla(f); } finally { ocupado = false; }
  }
  const quitarFondo = () => (ui.confirma = { titulo: di('ajustes.quitarFondo'), texto: di('ajustes.quitarFondoTexto'), boton: di('ajustes.quitarFondo'), peligro: true, hacer: async () => { await pedir(api.DELETE('/casa/pisos/{piso}/fondo', { params: { path: { piso } } })); refrescar('casa'); } });
  async function importar(ev: Event) {
    const i = ev.currentTarget as HTMLInputElement, a = i.files?.[0];
    i.value = '';
    error = '';
    if (!a) return;
    let l: E['Piso'][];
    try { l = JSON.parse(await a.text()); } catch { return void (error = di('ajustes.planoNoSeEntiende')); }
    ocupado = true;
    try {
      await pedir(api.POST('/casa/pisos/importar', { body: l }));
      await laCasa.renovar();
      refrescar('casa');
      vuelta++;
      piso = casa.pisos.some((p) => p.id === piso) ? piso : (casa.pisos[0]?.id ?? '');
      ui.avisar(di('ajustes.planoImportado', { n: casa.pisos.length }));
    } catch (f) { falla(f); } finally { ocupado = false; }
  }
</script>

<Titulo titulo={di('ajustes.plano')} nota={edita ? di('ajustes.planoNota') : di('ajustes.planoSoloVe')}>
  {#snippet acciones()}{#if importa}<label class="boton" class:ocupado><Icono n="subir" t={18} /> {di('ajustes.importarPlano')}<input class="solo-lector" type="file" accept="application/json,.json" onchange={importar} disabled={ocupado} /></label>{/if}{/snippet}
</Titulo>
{#if error}<p class="error-campo" role="alert">{error}</p>{/if}

{#key vuelta}
  {#if !pisos.length}
    <section class="vacio-plano">
      <h2>{di('ajustes.sinPlano')}</h2>
      <p>{importa ? di('ajustes.sinPlanoAdmin') : di('ajustes.sinPlanoOtros')}</p>
    </section>
  {:else}
    <div class="fila cab">
      <div class="fila" role="group" aria-label={di('ajustes.piso')}>{#each pisos as p (p.id)}<button class="boton chico" aria-pressed={piso === p.id} onclick={() => { piso = p.id; poniendo = null; }}>{p.titulo}</button>{/each}</div>
      {#if sube}
        <div class="fila">
          <label class="boton chico" class:ocupado><Icono n="subir" t={16} /> {fondo ? di('ajustes.cambiarFondo') : di('ajustes.subirFondo')}<input class="solo-lector" type="file" accept={TIPOS.join(',')} onchange={subir} disabled={ocupado} /></label>
          {#if fondo}<button class="boton chico plano" onclick={quitarFondo}>{di('ajustes.quitarFondo')}</button>{/if}
        </div>
      {/if}
    </div>
    <p class="tenue">{fondo ? di('ajustes.fondoDe', { tipo: fondo.tipo.replace('image/', '').replace('+xml', '').toUpperCase(), kb: Math.ceil(fondo.bytes / 1024) }) : di('ajustes.sinFondo')}</p>
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
    <div class="editor" class:poniendo={!!poniendo} onclick={toca}>
      <Plano {piso} rol="group" etiqueta={di('ajustes.planoDe', { piso: pisos.find((p) => p.id === piso)?.titulo ?? piso })}>
        {#each enPiso as e (e.id)}{@const q = enPlano(lugarDe(e)!)}
          {#if edita}
            <g class="eq mueve" transform="translate({q.x} {q.y})" role="button" tabindex="0" aria-label={di('ajustes.moverN', { nombre: e.nombre })}
              onpointerdown={(ev) => baja(ev, e)} onpointermove={anda} onpointerup={suelta} onkeydown={(ev) => tecla(ev, e)}><circle r="22" /><text y="52">{e.nombre}</text></g>
          {:else}
            <g class="eq" transform="translate({q.x} {q.y})" role="img" aria-label={e.nombre}><circle r="22" /><text y="52">{e.nombre}</text></g>
          {/if}
        {/each}
      </Plano>
    </div>
    {#if edita}
      <section class="bandeja">
        <h2>{di('ajustes.sinLugar', { n: sinLugar.length })}</h2>
        {#if poniendo}<p class="t-aviso">{di('ajustes.tocaDonde')}</p>{/if}
        <ul>{#each sinLugar as e (e.id)}<li><span>{e.nombre}</span><button class="boton chico" aria-pressed={poniendo === e.id} onclick={() => (poniendo = poniendo === e.id ? null : e.id)}>{di('ajustes.ponerEnPlano')}</button></li>{:else}<li class="tenue">{di('ajustes.todosTienenLugar')}</li>{/each}</ul>
        <p class="tenue">{di('ajustes.conTeclado')}</p>
      </section>
    {/if}
  {/if}
{/key}

<style>
  .cab { justify-content: space-between; align-items: center; gap: 1rem; margin-bottom: 0.6rem; } .ocupado { opacity: 0.6; pointer-events: none; }
  .editor { margin: 1rem 0 2rem; border: 1px solid var(--filo); } .poniendo { cursor: crosshair; }
  .eq circle { fill: var(--luz); stroke: #08080a; stroke-width: 5; } .eq text { fill: var(--t1); font-size: 30px; text-anchor: middle; paint-order: stroke; stroke: #08080a; stroke-width: 6px; }
  .mueve { cursor: grab; touch-action: none; } .mueve:focus-visible circle { stroke: var(--metal); stroke-width: 9; } .eq { outline: none; }
  .bandeja ul { display: grid; grid-template-columns: repeat(auto-fill, minmax(16rem, 1fr)); gap: 0.4rem 2rem; } .bandeja li { display: flex; justify-content: space-between; align-items: center; padding: 0.5rem 0; border-bottom: 1px solid var(--filo); }
  .vacio-plano { max-width: 40rem; padding: 3rem 0; } .vacio-plano h2 { margin-bottom: 1rem; }
</style>
