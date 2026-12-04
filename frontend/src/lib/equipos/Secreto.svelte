<script lang="ts">
  // La contraseña del equipo se escribe una vez y va directo al almacén de secretos: la interfaz nunca la vuelve a leer.
  import { di } from '#lib/idioma/idioma.svelte';
  import { api, Falla, pedir, type E } from '#lib/api/cliente';
  import { refrescar } from '#lib/estado/recurso.svelte';
  import { ui } from '#lib/estado/ui.svelte';
  import Dialogo from '#lib/componentes/Dialogo.svelte';
  let { equipo, alCerrar }: { equipo: E['Equipo']; alCerrar: () => void } = $props();
  let usuario = $state(''), contrasena = $state(''), error = $state('');
  async function poner(ev: SubmitEvent) {
    ev.preventDefault();
    try { await pedir(api.PUT('/equipos/{equipo}/secreto', { params: { path: { equipo: equipo.id } }, body: { usuario, contrasena } })); refrescar('inventario'); ui.avisar(di('equipos.contrasenaGuardada')); alCerrar(); } catch (f) { error = f instanceof Falla ? f.message : di('equipos.algoFallo'); } finally { contrasena = ''; }
  }
</script>

<Dialogo abierto titulo={di('equipos.contrasena', { nombre: equipo.nombre })} {alCerrar}>
  <form onsubmit={poner} autocomplete="off">
    <p class="tenue">{di('equipos.cuentaPropioEquipoGuarda')}</p>
    <label class="etiqueta">{di('equipos.usuario')} <input class="campo" bind:value={usuario} required autocomplete="off" /></label>
    <label class="etiqueta">{di('equipos.contrasena2')} <input class="campo" type="password" bind:value={contrasena} required autocomplete="new-password" /></label>
    {#if error}<p class="error-campo" role="alert">{error}</p>{/if}
    <div class="pie-dialogo"><button type="button" class="boton plano" onclick={alCerrar}>{di('equipos.cancelar')}</button><button class="boton principal">{di('equipos.guardar')}</button></div>
  </form>
</Dialogo>

<style>form { display: grid; gap: 1rem; }</style>
