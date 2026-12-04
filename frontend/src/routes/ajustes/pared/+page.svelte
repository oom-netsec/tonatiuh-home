<script lang="ts">
  import CabOrden from '#lib/componentes/CabOrden.svelte';
  import OrdenarPor from '#lib/componentes/OrdenarPor.svelte';
  import { Orden } from '#lib/componentes/orden.svelte';
  import { di, idioma, type Idioma } from '#lib/idioma/idioma.svelte';
  import { api, pedir, type E } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  import { usarPaneles } from '#lib/estado/paneles';
  import { sesion } from '#lib/estado/sesion.svelte';
  import { ui } from '#lib/estado/ui.svelte';
  import { hace, momento } from '#lib/formato';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Copiar from '#lib/componentes/Copiar.svelte';
  import Dialogo from '#lib/componentes/Dialogo.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  import Titulo from '#lib/componentes/Titulo.svelte';
  const r = sesion.puede('listarLlavesPared') ? usar('paredes', () => pedir(api.GET('/ajustes/paredes'))) : null; // el lector ni lo pide
  const rP = usarPaneles();
  const panel = (k: E['LlavePared'], id: string) => ui.intentar(async () => { await pedir(api.PUT('/ajustes/paredes/{llave}/panel', { params: { path: { llave: k.id } }, body: { panel: id || null } })); await r?.cargar(); }, di('ajustes.panelPuesto'));
  let nombre = $state(''), habla = $state<Idioma>(idioma.actual), llave = $state('');
  const liga = $derived(`${location.origin}/pared#llave=${llave}`);
  function crear(ev: SubmitEvent) {
    ev.preventDefault();
    const n = nombre.trim();
    ui.pin = { titulo: di('ajustes.llave', { v1: n }), texto: di('ajustes.pantallaPodraVerTodo'), boton: di('ajustes.crearLlave'), hacer: async (pin) => { const x = await pedir(api.POST('/ajustes/paredes', { params: { header: { 'X-Pin': pin } }, body: { nombre: n, idioma: habla } })); llave = x.llave; nombre = ''; await r?.cargar(); } };
  }
  const revocar = (k: E['LlavePared']) => (ui.pin = { titulo: di('ajustes.revocar2', { nombre: k.nombre }), texto: di('ajustes.esaPantallaDejaVer'), boton: di('ajustes.revocar'), peligro: true, hacer: async (pin) => { await pedir(api.DELETE('/ajustes/paredes/{llave}', { params: { path: { llave: k.id }, header: { 'X-Pin': pin } } })); ui.avisar(di('ajustes.revocada')); await r?.cargar(); } });
  const orden = new Orden<E['LlavePared']>('pared', { pantalla: (k) => k.nombre, idioma: (k) => k.idioma, creada: (k) => Date.parse(k.creada), panel: (k) => k.panel, ultima: (k) => (k.ultima ? Date.parse(k.ultima) : null) }); // 1.20
</script>

<Titulo titulo={di('ajustes.pared')} nota={di('ajustes.llavePantallaPierdeRevoca')} />
{#if !r}<p class="vacio">{di('ajustes.soloQuienAdministraVe')}</p>{:else}
  <form class="fila" onsubmit={crear}><label class="crece"><span class="solo-lector">{di('ajustes.nombrePantalla')}</span><input class="campo" bind:value={nombre} maxlength="40" placeholder={di('ajustes.nombrePantallaEjemploSala')} required /></label><label><span class="solo-lector">{di('ajustes.idioma')}</span><select class="campo" bind:value={habla}><option value="es" lang="es">{di('ajustes.espanol')}</option><option value="en" lang="en">{di('ajustes.ingles')}</option></select></label><button class="boton principal" disabled={!nombre.trim()}><Icono n="llave" t={18} /> {di('ajustes.crearLlave')}</button></form>
  <Cargar {r} forma="tabla" vacio={di('ajustes.ningunaPantallaTieneLlave')}>{#snippet children(l)}
    <div class="tabla-caja"><OrdenarPor o={orden} /><table class="tabla fichas"><thead><tr><CabOrden o={orden} k="pantalla">{di('ajustes.pantalla')}</CabOrden><CabOrden o={orden} k="idioma">{di('ajustes.idioma')}</CabOrden><CabOrden o={orden} k="creada">{di('ajustes.creada')}</CabOrden><CabOrden o={orden} k="panel">{di('ajustes.panelPared')}</CabOrden><CabOrden o={orden} k="ultima">{di('ajustes.ultimoUso')}</CabOrden><th></th></tr></thead><tbody>{#each orden.ordenar(l) as k (k.id)}<tr><td class="principal">{k.nombre}</td><td data-e={di('ajustes.idioma')}>{k.idioma === 'en' ? di('ajustes.ingles') : di('ajustes.espanol')}</td><td data-e={di('ajustes.creada')}>{momento(k.creada)}</td><td data-e={di('ajustes.panelPared')}><select class="campo" aria-label={di('ajustes.panelDe', { nombre: k.nombre })} value={k.panel ?? ''} onchange={(e) => panel(k, e.currentTarget.value)}><option value="">{di('ajustes.pantallaSiempre')}</option>{#each rP.datos?.paneles ?? [] as p (p.id)}<option value={p.id}>{p.nombre}</option>{/each}{#if k.panel && !rP.datos?.paneles.some((p) => p.id === k.panel)}<option value={k.panel}>{di('ajustes.panelDeOtro')}</option>{/if}</select></td><td data-e={di('ajustes.ultimoUso')}>{hace(k.ultima)}</td><td class="der"><button class="boton chico peligro" onclick={() => revocar(k)}>{di('ajustes.revocar')}</button></td></tr>{/each}</tbody></table></div>
  {/snippet}</Cargar>
{/if}
<Dialogo abierto={!!llave} titulo={di('ajustes.llaveCreada')} ancho="40rem" alCerrar={() => (llave = '')}>
  <p>{di('ajustes.muestraSolaVezAbre')}</p>
  <Copiar texto={liga} />
  <div class="pie-dialogo"><button class="boton principal" onclick={() => (llave = '')}>{di('ajustes.tengo')}</button></div>
</Dialogo>

<style>form { max-width: 44rem; margin-bottom: 2rem; }</style>
