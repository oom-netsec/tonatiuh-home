<script lang="ts">
  // Bloquear una MAC en el Wi-Fi: a quién, qué no alcanza, por qué, y PIN. Lo que se puede lo dice el núcleo al abrir.
  import { di } from '#lib/idioma/idioma.svelte';
  import { onMount, untrack } from 'svelte';
  import { api, Falla, pedir, type E } from '#lib/api/cliente';
  import { curso } from '#lib/estado/curso.svelte';
  import { vivo } from '#lib/estado/vivo.svelte';
  import Dialogo from '#lib/componentes/Dialogo.svelte';
  import Esqueleto from '#lib/componentes/Esqueleto.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  let props: { mac: string; alCerrar: () => void } = $props();
  const mac = untrack(() => props.mac), FUERTES = ['bloqueo.aviso.mac_rotatoria', 'bloqueo.aviso.no_llega', 'bloqueo.aviso.desde'], GENERALES = ['bloqueo.aviso.reinicio', 'bloqueo.aviso.alcance'];
  let x = $state.raw<E['PuedeBloquear'] | null>(null), motivo = $state(''), escrito = $state(''), entiendo = $state(false), pin = $state(''), error = $state(''), ocupado = $state(false);
  const fin = mac.slice(-5), limpia = (t: string) => t.trim().toLocaleLowerCase();
  const confirma = $derived(!!x && (x.nombre ? limpia(escrito) === limpia(x.nombre) : limpia(escrito).replaceAll(/[:-]/g, '') === fin.replace(':', '')));
  let soloCisco = $state(false); // 1.19: el controlador ya no lo ve (está en el TP-Link): reintentar no sirve
  const listo = $derived(confirma && entiendo && !!motivo.trim() && !!pin && !ocupado && !soloCisco);
  const donde = (p: E['PuedeBloquear']) => (!p.por || p.entraPor === 'no_se_sabe' ? di('red.entraNoSeSabe') : di(p.entraPor === 'cable' ? 'red.entraCable' : p.entraPor === 'otro_router' ? 'red.entraRouter' : 'red.entraControlador', { por: p.por }));
  const clave = (p: E['PuedeBloquear'], i: number) => (p.textos as Record<string, { clave: string }> | undefined)?.[`avisos.${i}`]?.clave ?? '';
  const fuerte = (p: E['PuedeBloquear'], i: number) => FUERTES.includes(clave(p, i));
  // Los generales van siempre, aunque los de esta MAC lleguen vacíos.
  const propios = (p: E['PuedeBloquear']) => p.avisos.flatMap((a, i) => (GENERALES.includes(clave(p, i)) ? [] : [{ a, fuerte: fuerte(p, i) }]));
  const mira = async () => { try { x = await pedir(api.GET('/red/wifi/bloqueos/{mac}', { params: { path: { mac } } })); error = ''; } catch (f) { error = f instanceof Falla ? f.message : di('comun.algoFallo'); } };
  onMount(() => void mira());
  // Si el controlador tardó, la lista llega después y avisa.
  $effect(() => vivo.al('inventario', (d) => { if (d.objeto === 'bloqueos' && !x) void mira(); }));

  async function manda(e: SubmitEvent) {
    e.preventDefault();
    if (!x || !listo) return;
    ocupado = true;
    error = '';
    try {
      curso.llega(await pedir(api.POST('/red/wifi/bloqueos', { params: { header: { 'X-Pin': pin } }, body: { accion: 'bloquear', mac, nombre: x.nombre, motivo: motivo.trim(), confirmado: true } })));
      props.alCerrar();
    } catch (f) {
      const m = f instanceof Falla ? f.message : di('comun.algoFallo');
      if (f instanceof Falla && f.codigo === 'nombre') { // ya es otro: se vuelve a confirmar
        escrito = '';
        entiendo = false;
        x = null;
        await mira();
        error = x ? di('red.yaEsOtro', { mensaje: m, nombre: (x as E['PuedeBloquear']).nombre ?? mac }) : m;
      } else { error = m; if (f instanceof Falla && f.clave === 'error.bloqueo.solo_cisco') soloCisco = true; }
    } finally { ocupado = false; pin = ''; }
  }
</script>

<Dialogo abierto titulo={di('red.bloquearA', { nombre: x?.nombre ?? di('red.sinNombreMac') })} alCerrar={props.alCerrar} ancho="34rem">
  {#if !x}{#if error}<p class="error-campo" role="alert">{error}</p>{:else}<Esqueleto forma="lineas" filas={3} />{/if}
    <div class="pie-dialogo"><button class="boton" onclick={props.alCerrar}>{di('comun.cerrar')}</button></div>
  {:else}
    <p class="mac mono">{mac}</p>
    <p class="tenue">{donde(x)}</p>
    {#if !x.puede}<p class="apunte" role="status"><Icono n="candado" t={18} /> {x.motivoNo}</p>
    {:else}
      <form onsubmit={manda}>
        <p>{di('red.seDesconecta')}</p>
        <ul><li><Icono n="info" t={18} /> <span>{di('red.avisoReinicio')}</span></li><li><Icono n="info" t={18} /> <span>{di('red.avisoAlcance')}</span></li>{#each propios(x) as y, i (i)}<li class:fuerte={y.fuerte}><Icono n={y.fuerte ? 'aviso' : 'info'} t={18} /> <span>{y.a}</span></li>{/each}</ul>
        <label class="casilla"><input type="checkbox" bind:checked={entiendo} required /> {di('red.leiAvisos')}</label>
        <label class="etiqueta">{di('red.motivoBloqueo')} <input class="campo" bind:value={motivo} maxlength="100" required autocomplete="off" /><span>{di('red.motivoAyuda')}</span></label>
        <label class="etiqueta">{x.nombre ? di('red.escribeNombre', { nombre: x.nombre }) : di('red.escribeMac', { mac: fin })} <input class="campo" bind:value={escrito} required autocomplete="off" autocapitalize="none" spellcheck="false" /></label>
        <label class="etiqueta">{di('comun.pin')} <input class="campo pin" type="password" inputmode="numeric" autocomplete="off" bind:value={pin} required /></label>
        {#if error}<p class="error-campo" role="alert">{error}</p>{/if}
        <div class="pie-dialogo"><button type="button" class="boton plano" onclick={props.alCerrar}>{di('comun.cancelar')}</button><button class="boton peligro" disabled={!listo}>{ocupado ? di('comun.mandando') : di('red.bloquear')}</button></div>
      </form>
    {/if}
    {#if !x.puede}<div class="pie-dialogo"><button class="boton principal" onclick={props.alCerrar}>{di('comun.cerrar')}</button></div>{/if}
  {/if}
</Dialogo>

<style>
  form { display: grid; gap: 1rem; } form p, .mac, .tenue { margin: 0; } .mac { font-size: 1.25rem; overflow-wrap: anywhere; } .tenue { margin-bottom: 1rem; } .pin { letter-spacing: 0.4em; font-family: var(--titulos); font-size: 1.3rem; }
  ul { display: grid; gap: 0.6rem; } li { display: grid; grid-template-columns: auto 1fr; gap: 0.7rem; color: var(--t2); } .fuerte { padding: 0.6rem 0 0.6rem 0.8rem; border-left: 2px solid var(--aviso); color: var(--t1); } .fuerte :global(svg) { color: var(--aviso); }
</style>
