<script lang="ts">
  // «Agregar aparato» (contrato 0.2): qué es → cómo se conecta → probar y guardar. Con ?conector= edita uno que ya está. Solo lectura: las escrituras siguen en sus archivos.
  import { di } from '#lib/idioma/idioma.svelte';
  import { goto } from '$app/navigation';
  import { page } from '$app/state';
  import { api, Falla, pedir, type E } from '#lib/api/cliente';
  import { refrescar, usar } from '#lib/estado/recurso.svelte';
  import { sesion } from '#lib/estado/sesion.svelte';
  import { ui } from '#lib/estado/ui.svelte';
  import { num } from '#lib/formato';
  import { armarBloque, falla, otroDestino, valoresDe, type Falla as FallaCampo, type Valor } from '#lib/equipos/conectores';
  import { FUENTE } from '#lib/operacion/nombres';
  import Icono from '#lib/componentes/Icono.svelte';
  import Letras from '#lib/movimiento/Letras.svelte';

  const puede = sesion.puede('ponerBloqueConector');
  const rT = puede ? usar('tipos-conector', () => pedir(api.GET('/conectores/tipos'))) : null;
  const rB = puede ? usar('bloques-conector', () => pedir(api.GET('/conectores/bloques')), 'conectores') : null;
  const editando = page.url.searchParams.get('conector') ?? '';
  let id = $state(editando), paso = $state(editando ? 1 : 0);
  // Lo que no tiene nada que pedir (lo pone el instalador) no se ofrece.
  const tipos = $derived((rT?.datos ?? []).filter((t) => t.campos.length || t.secretos.length));
  const tipo = $derived(tipos.find((t) => t.id === id));
  const guardado = $derived(rB?.datos?.find((b) => b.id === id));
  let valores = $state<Record<string, Valor>>({}), secretos = $state<Record<string, string | null | undefined>>({});
  let prueba = $state<E['PruebaConector'] | null>(null), probando = $state(false), guardando = $state(false), error = $state('');
  let listoPara = '';
  // Al elegir otro tipo (o al llegar lo guardado), los campos empiezan de nuevo; los secretos nunca vienen.
  $effect(() => { const k = `${id}|${!!rB?.datos}`; if (tipo && k !== listoPara) { listoPara = k; valores = valoresDe(tipo, guardado?.campos); secretos = {}; prueba = null; error = ''; } });
  const titulo = (t: E['TipoConector']) => (t.reconoce[0] ? `${t.reconoce[0].marca} · ${t.reconoce[0].modelo}` : t.id);
  const FALLAS: Record<FallaCampo, () => string> = { falta: () => di('equipos.faltaEste'), ip: () => di('equipos.fallaIp'), puerto: () => di('equipos.fallaPuerto'), url: () => di('equipos.fallaUrl'), huella: () => di('equipos.fallaHuella'), mac: () => di('equipos.fallaMac'), direccion: () => di('equipos.fallaDireccion'), json: () => di('equipos.fallaJson') };
  const fallas = $derived(tipo ? tipo.campos.map((c) => [c.nombre, falla(c.tipo, valores[c.nombre] ?? '', c.opcional)] as const).filter(([, f]) => f) : []);
  // Con otro destino, lo guardado no viaja: cada secreto que estaba puesto se vuelve a escribir (auditoría 0.2).
  const otro = $derived(!!tipo && otroDestino(tipo, valores, guardado?.campos));
  const puesto = (n: string) => !otro && !!guardado?.secretos[n] && secretos[n] === undefined;
  const pide = (s: { nombre: string; opcional: boolean }) => !s.opcional || (otro && !!guardado?.secretos[s.nombre]);
  const faltaSecreto = $derived(!!tipo?.secretos.some((s) => pide(s) && !puesto(s.nombre) && !secretos[s.nombre]));
  const completo = $derived(!!tipo && !fallas.length && !faltaSecreto);
  const bloque = () => armarBloque(tipo!, valores, secretos);
  const elegir = (t: string) => { id = t; paso = 1; };
  // Cualquier cambio deja vieja la prueba anterior.
  $effect(() => { void JSON.stringify(valores); void JSON.stringify(secretos); prueba = null; });

  async function probar() {
    probando = true; error = '';
    try { prueba = await pedir(api.POST('/conectores/{conector}/probar', { params: { path: { conector: id } }, body: bloque() })); } catch (f) { error = f instanceof Falla ? f.message : di('equipos.algoFallo'); } finally { probando = false; }
  }
  async function guardar() {
    guardando = true; error = '';
    try {
      await pedir(api.PUT('/conectores/{conector}/bloque', { params: { path: { conector: id } }, body: bloque() }));
      refrescar('conectores'); refrescar('fuentes');
      ui.avisar(di('equipos.aparatoGuardado', { nombre: titulo(tipo!) }));
      void goto('/ajustes/fuentes');
    } catch (f) { error = f instanceof Falla ? f.message : di('equipos.algoFallo'); } finally { guardando = false; }
  }
  const quitar = () => (ui.confirma = { titulo: di('equipos.quitarAparato', { nombre: titulo(tipo!) }), texto: tipo!.deFabrica ? di('equipos.quitarAparatoFabrica') : di('equipos.quitarAparatoTexto'), boton: di('equipos.quitar'), peligro: true, hacer: async () => { await pedir(api.DELETE('/conectores/{conector}/bloque', { params: { path: { conector: id } } })); refrescar('conectores'); refrescar('fuentes'); void goto('/ajustes/fuentes'); } });
</script>

<div class="agregar">
  <header><a class="enlace" href="/equipos/aparatos">{di('comun.aparatos')}</a><h1><Letras texto={editando ? di('equipos.configurarAparato') : di('equipos.agregarAparato')} /></h1></header>
  {#if !puede}<p class="vacio">{di('equipos.soloAdminAgrega')}</p>
  {:else}
    <p class="tenue nota">{di('equipos.agregarSoloLee')}</p>
    {#if paso === 0}
      <h2>{di('equipos.queAparato')}</h2>
      <div class="opciones">
        {#each tipos as t (t.id)}<button class="op" aria-pressed={id === t.id} onclick={() => elegir(t.id)}><b>{titulo(t)}</b><span class="tenue">{t.fuentes.map((f) => FUENTE[f] ?? f).join(', ')}</span>{#if rB?.datos?.some((b) => b.id === t.id)}<span class="chip">{di('equipos.yaConfigurado')}</span>{/if}</button>{/each}
      </div>
    {:else if tipo}
      <h2>{titulo(tipo)}</h2>
      {#if tipo.saleAInternet}<p class="t-aviso fila"><Icono n="aviso" t={16} /> {di('equipos.saleAInternet')}</p>{/if}
      <form class="campos" onsubmit={(e) => e.preventDefault()}>
        {#each tipo.campos as c (c.nombre)}{@const f = falla(c.tipo, valores[c.nombre] ?? '', c.opcional)}
          {#if c.tipo === 'si'}<label class="casilla ancho"><input type="checkbox" bind:checked={() => !!valores[c.nombre], (v) => (valores[c.nombre] = v)} /> {c.etiqueta}</label>
          {:else if c.tipo === 'lista' || c.tipo === 'mapa' || c.tipo === 'campos'}
            <label class="etiqueta ancho">{c.etiqueta}{c.opcional ? ` ${di('equipos.opcional')}` : ''} <textarea class="campo mono" rows="3" spellcheck="false" bind:value={() => String(valores[c.nombre] ?? ''), (v) => (valores[c.nombre] = v)} aria-invalid={!!f && String(valores[c.nombre] ?? '').trim() !== ''}></textarea></label>
            {#if f && String(valores[c.nombre] ?? '').trim()}<p class="error-campo ancho">{FALLAS[f]()}</p>{/if}
          {:else}
            <div><label class="etiqueta">{c.etiqueta}{c.opcional ? ` ${di('equipos.opcional')}` : ''} <input class="campo mono" spellcheck="false" autocapitalize="none" bind:value={() => String(valores[c.nombre] ?? ''), (v) => (valores[c.nombre] = v)} aria-invalid={!!f && String(valores[c.nombre] ?? '').trim() !== ''} /></label>
            {#if f && f !== 'falta'}<p class="error-campo">{FALLAS[f]()}</p>{/if}</div>
          {/if}
        {/each}
        {#each tipo.secretos as s (s.nombre)}
          <div class="secreto">
            {#if puesto(s.nombre)}
              <p class="etiqueta">{s.etiqueta}</p>
              <p class="fila"><span class="chip">{di('equipos.puesto')}</span><button type="button" class="boton chico" onclick={() => (secretos[s.nombre] = '')}>{di('equipos.cambiar')}</button><button type="button" class="boton chico plano" onclick={() => (secretos[s.nombre] = null)}>{di('equipos.quitar')}</button></p>
            {:else if secretos[s.nombre] === null && !otro}
              <p class="etiqueta">{s.etiqueta}</p>
              <p class="fila"><span class="t-aviso">{di('equipos.seQuitara')}</span><button type="button" class="boton chico plano" onclick={() => (secretos[s.nombre] = undefined)}>{di('equipos.deshacer')}</button></p>
            {:else}
              <label class="etiqueta">{s.etiqueta}{s.opcional && !pide(s) ? ` ${di('equipos.opcional')}` : ''} <input class="campo" type="password" autocomplete="new-password" bind:value={() => secretos[s.nombre] ?? '', (v) => (secretos[s.nombre] = v)} /></label>
            {/if}
          </div>
        {/each}
      </form>
      {#if otro && tipo.secretos.some((s) => guardado?.secretos[s.nombre])}<p class="t-aviso fila" role="status"><Icono n="aviso" t={16} /> {di('equipos.otroDestino')}</p>{/if}
      <p class="tenue">{di('equipos.secretosNuncaSeMuestran')}</p>

      <section class="probar" aria-live="polite">
        <button class="boton" disabled={!completo || probando} onclick={probar}><Icono n="red" t={18} /> {probando ? di('equipos.probando') : di('equipos.probarConexion')}</button>
        {#if prueba?.ok}
          <p class="t-ok">{di('equipos.leyoEn', { tiempo: `${num(prueba.duracionMs / 1000, 1)} s` })}</p>
          <ul>{#each prueba.leido as l (l.fuente)}<li><b>{FUENTE[l.fuente] ?? l.fuente}</b>{l.conteo != null ? `: ${num(l.conteo)}` : ''}{l.version ? ` · ${di('equipos.versionDe', { version: l.version })}` : ''}</li>{/each}</ul>
        {:else if prueba}<p class="error-campo" role="alert">{di('equipos.noLeyo', { error: prueba.error ?? di('equipos.algoFallo') })}</p>{/if}
        {#if error}<p class="error-campo" role="alert">{error}</p>{/if}
      </section>

      <div class="pie">
        {#if editando && guardado}<button class="boton plano peligro" onclick={quitar}>{di('equipos.quitarEsteAparato')}</button>{:else if !editando}<button class="boton plano" onclick={() => (paso = 0)}><Icono n="atras" t={18} /> {di('equipos.atras')}</button>{/if}
        <span class="fila">{#if completo && !prueba?.ok}<span class="tenue">{di('equipos.sinProbar')}</span>{/if}<button class="boton principal" disabled={!completo || guardando} onclick={guardar}>{guardando ? di('equipos.guardando') : di('equipos.guardar')}</button></span>
      </div>
    {:else if rT?.datos && rB?.datos}<p class="vacio">{di('equipos.conectorNoExiste')}</p>{/if}
  {/if}
</div>

<style>
  .agregar { max-width: 68rem; margin: 0 auto; padding-top: clamp(1.6rem, 4vh, 3rem); } header { display: grid; gap: 0.5rem; justify-items: start; margin-bottom: 1rem; }
  .nota { margin-bottom: 2rem; max-width: 52rem; } h2 { font-size: 1.7rem; margin-bottom: 1.3rem; font-weight: 300; }
  .opciones { display: grid; grid-template-columns: repeat(auto-fill, minmax(17rem, 1fr)); gap: 0.9rem; }
  .op { display: grid; gap: 0.3rem; justify-items: start; padding: 1.1rem 1.2rem; border: 1px solid var(--filo-fuerte); border-radius: var(--corte); corner-shape: bevel; background: var(--fondo-1); text-align: left; cursor: pointer; font-size: 0.9rem; } .op b { font: 400 1.1rem var(--titulos); } .op:hover, .op[aria-pressed='true'] { border-color: var(--metal); }
  .campos { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 1.1rem 1.6rem; margin-bottom: 1rem; } .ancho { grid-column: 1 / -1; } .secreto p { margin: 0 0 0.4rem; } .secreto .fila { gap: 0.6rem; align-items: center; }
  .probar { display: grid; gap: 0.7rem; justify-items: start; margin: 1.6rem 0; padding: 1.2rem 0; border-top: 1px solid var(--filo); } .probar ul { margin: 0; }
  .pie { display: flex; justify-content: space-between; align-items: center; gap: 1rem; padding-top: 1.4rem; border-top: 1px solid var(--filo); } .pie .fila { gap: 1rem; align-items: center; margin-left: auto; }
  @media (max-width: 620px) { .campos { grid-template-columns: minmax(0, 1fr); } }
</style>
