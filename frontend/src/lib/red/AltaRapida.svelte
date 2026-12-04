<script lang="ts">
  // Lo mínimo para dar de alta un equipo detectado; el resto se completa en su expediente.
  import { di } from '#lib/idioma/idioma.svelte';
  import { api, Falla, pedir, type E } from '#lib/api/cliente';
  import { usarCatalogos } from '#lib/estado/lecturas';
  import { ipUtil, tipo as nombreTipo } from '#lib/formato';
  import Dialogo from '#lib/componentes/Dialogo.svelte';
  let { mac, alCerrar, alCrear }: { mac: E['PorAprobar']; alCerrar: () => void; alCrear: (e: E['Equipo']) => void } = $props();
  const cat = usarCatalogos();
  let nombre = $state(''), tipo = $state(''), error = $state(''), ocupado = $state(false);
  async function crear(ev: SubmitEvent) {
    ev.preventDefault();
    ocupado = true;
    try { alCrear(await pedir(api.POST('/equipos', { body: { nombre: nombre.trim(), tipo, icono: tipo, macs: [mac.mac] } }))); } catch (f) { error = f instanceof Falla ? f.message : di('red.algoFallo'); } finally { ocupado = false; }
  }
</script>

<Dialogo abierto titulo={di('red.aprobarEquipo')} {alCerrar}>
  <form onsubmit={crear}>
    <p class="tenue">{di('red.visto', { fabricante: mac.fabricante || di('red.sinFabricante'), donde: mac.donde, ip: ipUtil(mac.ip) ? di('red.conIp', { ip: mac.ip }) : '' })} <span class="mono">{mac.mac}</span>{mac.macPrivada ? di('red.macPrivadaPuedeCambiar') : ''}</p>
    <label class="etiqueta">{di('red.nombre')} <input class="campo" bind:value={nombre} required maxlength="40" /></label>
    <label class="etiqueta">{di('red.tipo')} <select class="campo" bind:value={tipo} required><option value="" disabled>{di('red.elige')}</option>{#each cat.datos?.tipos ?? [] as t (t)}<option value={t}>{nombreTipo(t)}</option>{/each}</select></label>
    {#if error}<p class="error-campo" role="alert">{error}</p>{/if}
    <div class="pie-dialogo"><button type="button" class="boton plano" onclick={alCerrar}>{di('red.cancelar')}</button><button class="boton principal" disabled={ocupado || !nombre.trim() || !tipo}>{di('red.darAlta')}</button></div>
  </form>
</Dialogo>

<style>form { display: grid; gap: 1rem; }</style>
