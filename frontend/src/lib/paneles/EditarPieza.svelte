<script lang="ts">
  // Los datos de una pieza, según su tipo.
  import { di } from '#lib/idioma/idioma.svelte';
  import { api, pedir } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  import { usarEquipos, usarResumen, usarSwitch } from '#lib/estado/lecturas';
  import { PISOS } from '#lib/casa/iso';
  import { metrica } from '#lib/operacion/nombres';
  import { buscable } from '#lib/formato';
  import { ANCHO, ALTO } from './rejilla';
  import { incompleta, nombrePieza, type Pieza } from './tipos';
  let { p, alGuardar, alCerrar }: { p: Pieza; alGuardar: (p: Pieza) => void; alCerrar: () => void } = $props();
  // svelte-ignore state_referenced_locally (se monta uno por pieza)
  let b = $state<Pieza>(structuredClone($state.snapshot(p))), q = $state('');
  const cams = usar('camaras', () => pedir(api.GET('/camaras')), 'inventario'), eq = usarEquipos(), sw = usarSwitch(), res = usarResumen(), claves = usar('claves', () => pedir(api.GET('/operacion/metricas')));
  const nom = (k: string) => metrica(k, (id) => eq.datos?.find((e) => e.id === id)?.nombre);
  const equipos = $derived((eq.datos ?? []).filter((e) => e.etapa === 'en_uso' && (!q || buscable(e.nombre).includes(buscable(q)))));
  const cambia = (l: string[] | undefined, id: string, si: boolean) => (si ? [...(l ?? []), id] : (l ?? []).filter((x) => x !== id));
  function guarda(ev: SubmitEvent) {
    ev.preventDefault();
    const x: Pieza = $state.snapshot(b);
    x.titulo = x.titulo?.trim() || null;
    for (const k of ['equipos', 'personas'] as const) if (!x[k]?.length) delete x[k]; // sin él, todos
    if (!x.piso) delete x.piso;
    alGuardar(x);
  }
</script>

<form onsubmit={guarda}>
  <label class="etiqueta">{di('paneles.titulo')}<input class="campo" value={b.titulo ?? ''} oninput={(e) => (b.titulo = e.currentTarget.value)} maxlength="40" placeholder={nombrePieza({ ...b, titulo: null })} autocomplete="off" /></label>
  {#if b.tipo === 'camaras'}<fieldset><legend>{di('paneles.cuales')}</legend>{#each cams.datos ?? [] as c (c.id)}<label class="casilla"><input type="checkbox" checked={b.camaras?.includes(c.id)} disabled={!b.camaras?.includes(c.id) && (b.camaras?.length ?? 0) >= 16} onchange={(e) => (b.camaras = cambia(b.camaras, c.id, e.currentTarget.checked))} /> {c.nombre}</label>{/each}</fieldset>
  {:else if b.tipo === 'estados'}<fieldset><legend>{di('paneles.cualesONinguno')}</legend><label class="etiqueta">{di('paneles.buscar')}<input class="campo" bind:value={q} autocomplete="off" /></label><div class="rollo">{#each equipos as e (e.id)}<label class="casilla"><input type="checkbox" checked={b.equipos?.includes(e.id)} disabled={!b.equipos?.includes(e.id) && (b.equipos?.length ?? 0) >= 40} onchange={(ev) => (b.equipos = cambia(b.equipos, e.id, ev.currentTarget.checked))} /> {e.nombre}</label>{/each}</div></fieldset>
  {:else if b.tipo === 'presencia'}<fieldset><legend>{di('paneles.cualesONinguno')}</legend>{#each res.datos?.presencia ?? [] as x (x.equipo)}<label class="casilla"><input type="checkbox" checked={b.personas?.includes(x.equipo)} onchange={(ev) => (b.personas = cambia(b.personas, x.equipo, ev.currentTarget.checked))} /> {x.nombre}</label>{/each}</fieldset>
  {:else if b.tipo === 'cifra' || b.tipo === 'grafica'}<label class="etiqueta">{di('paneles.medicion')}<select class="campo" bind:value={b.metrica} required><option value={undefined}>—</option>{#each [...new Set([...(b.metrica ? [b.metrica] : []), ...(claves.datos ?? [])])] as k (k)}<option value={k}>{nom(k)}</option>{/each}</select></label>
    {#if b.tipo === 'grafica'}<label class="etiqueta">{di('paneles.cuanto')}<select class="campo" bind:value={b.horas}>{#each [6, 24, 72, 168] as h (h)}<option value={h}>{di('paneles.horas', { n: h })}</option>{/each}</select></label>{/if}
  {:else if b.tipo === 'puerto'}<label class="etiqueta">{di('paneles.puerto')}<select class="campo" bind:value={b.puerto} required><option value={undefined}>—</option>{#each [...new Set([...(b.puerto ? [b.puerto] : []), ...(sw.datos?.puertos.map((x) => x.puerto) ?? [])])] as x (x)}<option value={x}>{x} {sw.datos?.puertos.find((y) => y.puerto === x)?.descripcion ?? ''}</option>{/each}</select></label>
  {:else if b.tipo === 'plano'}<label class="etiqueta">{di('paneles.piso')}<select class="campo" value={b.piso ?? ''} onchange={(e) => (b.piso = e.currentTarget.value || undefined)}><option value="">{di('paneles.todaLaCasa')}</option>{#each PISOS as x (x.id)}<option value={x.id}>{x.titulo}</option>{/each}</select></label>{/if}
  <div class="fila"><label class="etiqueta">{di('paneles.ancho')}<input class="campo" type="number" min="1" max={ANCHO} bind:value={b.ancho} /></label><label class="etiqueta">{di('paneles.alto')}<input class="campo" type="number" min="1" max={ALTO} bind:value={b.alto} /></label></div>
  <div class="pie-dialogo"><button type="button" class="boton plano" onclick={alCerrar}>{di('comun.cancelar')}</button><button class="boton principal" disabled={incompleta(b) || !(b.ancho >= 1 && b.ancho <= ANCHO && b.alto >= 1 && b.alto <= ALTO)}>{di('paneles.listo')}</button></div>
</form>

<style>form { display: grid; gap: 1.1rem; } fieldset { margin: 0; padding: 0; border: 0; } legend { color: var(--t2); font-size: 0.85rem; } .rollo { max-height: 16rem; overflow: auto; } .fila .campo { width: 6rem; }</style>
