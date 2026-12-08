<script lang="ts">
  import CabOrden from '#lib/componentes/CabOrden.svelte';
  import OrdenarPor from '#lib/componentes/OrdenarPor.svelte';
  import { Orden } from '#lib/componentes/orden.svelte';
  import { di } from '#lib/idioma/idioma.svelte';
  import { api, Falla, pedir, type E } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  import { sesion } from '#lib/estado/sesion.svelte';
  import { ui } from '#lib/estado/ui.svelte';
  import { hace } from '#lib/formato';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Dialogo from '#lib/componentes/Dialogo.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  import Titulo from '#lib/componentes/Titulo.svelte';
  const r = sesion.puede('listarUsuarios') ? usar('usuarios', () => pedir(api.GET('/ajustes/usuarios'))) : null; // el lector ni lo pide
  let abierto = $state(false), edita = $state.raw<E['Usuario'] | null>(null), errorF = $state('');
  let f = $state({ usuario: '', nombre: '', rol: 'lector' as 'admin' | 'lector', contrasena: '', activo: true });
  function abrir(u: E['Usuario'] | null) { edita = u; f = u ? { usuario: u.usuario, nombre: u.nombre, rol: u.rol, contrasena: '', activo: u.activo } : { usuario: '', nombre: '', rol: 'lector', contrasena: '', activo: true }; errorF = ''; abierto = true; }
  function guardar(ev: SubmitEvent) {
    ev.preventDefault();
    errorF = '';
    const u = edita, { contrasena, ...d } = $state.snapshot(f), body = { ...d, usuario: d.usuario.trim(), nombre: d.nombre.trim(), ...(contrasena ? { contrasena } : {}) };
    abierto = false;
    f.contrasena = '';
    ui.pin = { titulo: u ? di('ajustes.cambiar2', { nombre: u.nombre }) : di('ajustes.crearUsuario'), texto: di('ajustes.administrarUsuariosPidePin'), boton: u ? di('ajustes.guardar') : di('ajustes.crear'), hacer: async (pin) => {
      const header = { 'X-Pin': pin };
      try {
        if (u) await pedir(api.PATCH('/ajustes/usuarios/{usuario}', { params: { path: { usuario: u.id }, header }, body })); else await pedir(api.POST('/ajustes/usuarios', { params: { header }, body }));
      } catch (x) {
        if (!(x instanceof Falla) || ['pin', 'bloqueado'].includes(x.codigo)) throw x; // the PIN dialog says it
        // Audit: the server said no to the data, so back to the form with everything that was typed.
        f.contrasena = contrasena ?? ''; errorF = x.message; abierto = true;
        return;
      }
      ui.avisar(u ? di('ajustes.guardado') : di('ajustes.usuarioCreado'));
      await r?.cargar();
    } };
  }
  const borrar = (u: E['Usuario']) => (ui.pin = { titulo: di('ajustes.borrar2', { nombre: u.nombre }), texto: di('ajustes.pierdeAccesoCierranSus'), boton: di('ajustes.borrar'), peligro: true, hacer: async (pin) => { await pedir(api.DELETE('/ajustes/usuarios/{usuario}', { params: { path: { usuario: u.id }, header: { 'X-Pin': pin } } })); ui.avisar(di('ajustes.borrado')); await r?.cargar(); } });
  const orden = new Orden<E['Usuario']>('usuarios', { nombre: (u) => u.nombre, usuario: (u) => u.usuario, papel: (u) => u.rol, ultima: (u) => (u.ultimaEntrada ? Date.parse(u.ultimaEntrada) : null) }); // 1.20
</script>

<Titulo titulo={di('ajustes.usuarios')}>{#snippet acciones()}{#if sesion.esAdmin}<button class="boton principal" onclick={() => abrir(null)}><Icono n="mas" t={18} /> {di('ajustes.crearUsuario')}</button>{/if}{/snippet}</Titulo>
{#if !r}<p class="vacio">{di('ajustes.soloQuienAdministraVe3')}</p>{:else}
  <Cargar {r} forma="tabla">{#snippet children(l)}
    <div class="tabla-caja"><OrdenarPor o={orden} /><table class="tabla fichas"><thead><tr><CabOrden o={orden} k="nombre">{di('ajustes.nombre')}</CabOrden><CabOrden o={orden} k="usuario">{di('ajustes.usuario')}</CabOrden><CabOrden o={orden} k="papel">{di('ajustes.papel')}</CabOrden><CabOrden o={orden} k="ultima">{di('ajustes.ultimaEntrada')}</CabOrden><th></th></tr></thead>
      <tbody>{#each orden.ordenar(l) as u (u.id)}<tr><td class="principal">{u.nombre}{#if !u.activo}<span class="chip inac">{di('ajustes.sinAcceso')}</span>{/if}</td><td data-e={di('ajustes.usuario')} class="mono">{u.usuario}</td><td data-e={di('ajustes.papel')}>{u.rol === 'admin' ? di('ajustes.administra') : di('ajustes.veTodoCambiaNada')}</td><td data-e={di('ajustes.ultimaEntrada')}>{hace(u.ultimaEntrada)}</td><td class="der"><div class="fila botones"><button class="boton chico" onclick={() => abrir(u)}>{di('ajustes.cambiar')}</button>{#if u.usuario !== sesion.datos?.usuario}<button class="boton chico peligro" onclick={() => borrar(u)}>{di('ajustes.borrar')}</button>{/if}</div></td></tr>{/each}</tbody></table></div>
  {/snippet}</Cargar>
{/if}
<Dialogo bind:abierto titulo={edita ? di('ajustes.cambiar2', { nombre: edita.nombre }) : di('ajustes.crearUsuario')}>
  <form onsubmit={guardar} autocomplete="off">
    <label class="etiqueta">{di('ajustes.nombre')} <input class="campo" bind:value={f.nombre} required maxlength="60" /></label>
    <label class="etiqueta">{di('ajustes.usuario')} <input class="campo" bind:value={f.usuario} required autocapitalize="none" spellcheck="false" autocomplete="off" /></label>
    <label class="etiqueta">{di('ajustes.papel')} <select class="campo" bind:value={f.rol}><option value="lector">{di('ajustes.veTodoCambiaNada')}</option><option value="admin">{di('ajustes.administra')}</option></select></label>
    <label class="etiqueta">{edita ? di('ajustes.contrasenaNuevaVaciaCambia') : di('ajustes.contrasena')} <input class="campo" type="password" bind:value={f.contrasena} required={!edita} minlength="12" autocomplete="new-password" /><span>{di('ajustes.doceCaracteresMas')}</span></label>
    <label class="casilla"><input type="checkbox" bind:checked={f.activo} /> {di('ajustes.puedeEntrar')}</label>
    {#if errorF}<p class="error-campo" role="alert">{errorF}</p>{/if}
    <div class="pie-dialogo"><button type="button" class="boton plano" onclick={() => (abierto = false)}>{di('ajustes.cancelar')}</button><button class="boton principal">{di('ajustes.seguirPin')}</button></div>
  </form>
</Dialogo>

<style>form { display: grid; gap: 1rem; } .botones { justify-content: flex-end; gap: 0.4rem; } .inac { margin-left: 0.8rem; }</style>
