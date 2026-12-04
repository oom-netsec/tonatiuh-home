<script lang="ts" module>
  // Fuera del componente: cambiar de idioma vuelve a armar la página y lo escrito no se pierde.
  const NUEVO = { paso: 0, codigo: '', ficha: '', usuario: '', contrasena: '', contrasena2: '', pin: '', pin2: '', velocidad: true, proveedor: '', casa: '' };
  const w = $state({ ...NUEVO });
</script>

<script lang="ts">
  import { api, Falla, pedir, type E } from '#lib/api/cliente';
  import { di, idioma, type Idioma } from '#lib/idioma/idioma.svelte';
  let estado = $state<E['PrimerArranque'] | null>(null), error = $state(''), ocupado = $state(false), hecho = $state(false);
  pedir(api.GET('/primer-arranque')).then((x) => (estado = x), (f) => (error = f instanceof Falla ? f.message : di('comun.algoFallo')));
  const huella = $derived(estado?.huellaCA.match(/.{2}/g)?.join(':') ?? '');

  /** Lo que cada paso revisa antes de seguir; un texto si algo falta. */
  const revisa: Record<number, () => string> = {
    2: () => (!/^[a-z0-9_.-]{3,30}$/.test(w.usuario) ? di('arranque.usuarioForma') : w.contrasena.length < 12 ? di('arranque.contrasenaCorta') : w.contrasena !== w.contrasena2 ? di('arranque.noCoinciden') : ''),
    3: () => (!/^[0-9]{6,8}$/.test(w.pin) ? di('arranque.pinForma') : w.pin !== w.pin2 ? di('arranque.noCoinciden') : ''),
  };

  async function seguir(e: SubmitEvent) {
    e.preventDefault();
    if (ocupado) return;
    error = revisa[w.paso]?.() ?? '';
    if (error) return;
    ocupado = true;
    try {
      if (w.paso === 0) {
        if (!/^[A-Za-z0-9]{8}$/.test(w.codigo.trim())) { error = di('arranque.codigoForma'); return; }
        w.ficha = (await pedir(api.POST('/primer-arranque/reclamar', { body: { codigo: w.codigo.trim() } }))).ficha;
      } else if (w.paso === 5) {
        const opcional = (k: 'proveedor' | 'casa') => (w[k].trim() ? { [k]: w[k].trim() } : {});
        await pedir(api.POST('/primer-arranque/terminar', { body: { ficha: w.ficha, idioma: idioma.actual, admin: { usuario: w.usuario, contrasena: w.contrasena }, pin: w.pin, velocidad: w.velocidad, ...opcional('proveedor'), ...opcional('casa') } }));
        Object.assign(w, NUEVO); // ni la contraseña ni el PIN se quedan en memoria
        hecho = true;
        return;
      }
      w.paso++;
    } catch (f) {
      error = f instanceof Falla ? f.message : di('comun.algoFallo');
      if (f instanceof Falla && f.codigo === 'ficha') w.paso = 0; // venció: otra vez el código
    } finally { ocupado = false; }
  }
  const atras = () => { error = ''; w.paso--; };
  const otroIdioma = (i: Idioma) => void idioma.cambiar(i).catch(() => {});
</script>

<main>
  <div class="alba" aria-hidden="true"></div>
  <section>
    <img class="sol" src="/marca/sol-oro.svg" alt="" width="120" height="120" />
    {#if hecho || (estado && !estado.pendiente)}
      <h1>{di('arranque.listo')}</h1>
      {#if hecho}
        <div class="huella"><h2>{di('arranque.huella')}</h2><code>{huella}</code><p class="tenue">{di('arranque.huellaAyuda')}</p></div>
      {:else}<p class="tenue">{di('arranque.yaHecho')}</p>{/if}
      <a class="boton principal" href="/">{di('comun.entrar')}</a>
    {:else}
      <h1>{di('arranque.titulo')}</h1>
      {#if estado}
        <p class="tenue">{di('arranque.paso', { n: w.paso + 1 })}</p>
        <form onsubmit={seguir}>
          {#if w.paso === 0}
            <label class="etiqueta">{di('arranque.codigo')} <input class="campo mono" bind:value={w.codigo} maxlength="8" autocomplete="one-time-code" autocapitalize="characters" spellcheck="false" required /></label>
            <p class="tenue">{di('arranque.codigoAyuda')}</p>
          {:else if w.paso === 1}
            <fieldset><legend class="etiqueta">{di('arranque.idioma')}</legend>
              {#each [['es', di('arranque.espanol')], ['en', di('arranque.ingles')]] as const as [i, nombre] (i)}<label class="opcion"><input type="radio" name="idioma" value={i} checked={idioma.actual === i} onchange={() => otroIdioma(i)} /> {nombre}</label>{/each}
            </fieldset>
          {:else if w.paso === 2}
            <p>{di('arranque.cuenta')}</p>
            <label class="etiqueta">{di('comun.usuario')} <input class="campo" bind:value={w.usuario} autocomplete="username" autocapitalize="none" spellcheck="false" required /></label>
            <label class="etiqueta">{di('comun.contrasena2')} <input class="campo" type="password" bind:value={w.contrasena} autocomplete="new-password" required /></label>
            <label class="etiqueta">{di('arranque.repiteContrasena')} <input class="campo" type="password" bind:value={w.contrasena2} autocomplete="new-password" required /></label>
          {:else if w.paso === 3}
            <label class="etiqueta">{di('arranque.pin')} <input class="campo mono" type="password" inputmode="numeric" bind:value={w.pin} autocomplete="off" required /></label>
            <label class="etiqueta">{di('arranque.repitePin')} <input class="campo mono" type="password" inputmode="numeric" bind:value={w.pin2} autocomplete="off" required /></label>
            <p class="tenue">{di('arranque.pinAyuda')}</p>
          {:else if w.paso === 4}
            <label class="opcion"><input type="checkbox" bind:checked={w.velocidad} /> {di('arranque.velocidad')}</label>
            <p class="tenue">{di('arranque.velocidadAviso')}</p>
          {:else}
            <p class="tenue">{di('arranque.opcionales')}</p>
            <label class="etiqueta">{di('arranque.proveedor')} <input class="campo" bind:value={w.proveedor} maxlength="60" /></label>
            <p class="tenue">{di('arranque.proveedorAyuda')}</p>
            <label class="etiqueta">{di('arranque.casa')} <input class="campo" bind:value={w.casa} maxlength="60" /></label>
          {/if}
          {#if error}<p class="error-campo" role="alert">{error}</p>{/if}
          <div class="botones">
            {#if w.paso > 1}<button type="button" class="boton" onclick={atras}>{di('arranque.atras')}</button>{/if}
            <button class="boton principal" disabled={ocupado}>{w.paso === 5 ? di('arranque.terminar') : di('arranque.seguir')}</button>
          </div>
        </form>
      {:else if error}<p class="error-campo" role="alert">{error}</p>{/if}
    {/if}
  </section>
</main>

<style>
  main { position: relative; display: grid; place-items: center; min-height: 100dvh; padding: 2rem var(--margen); overflow: hidden; }
  .alba { position: absolute; left: 50%; top: 50%; width: min(78rem, 180vw); aspect-ratio: 1.5; translate: -50% -66%; background: var(--halo) center / 100% 100% no-repeat; opacity: 0.55; pointer-events: none; }
  section { position: relative; display: grid; justify-items: center; gap: 1.2rem; width: min(26rem, 100%); text-align: center; }
  .sol { width: 6rem; height: 6rem; }
  form { display: grid; gap: 1.1rem; width: 100%; text-align: left; }
  fieldset { display: grid; gap: 0.6rem; margin: 0; padding: 0; border: 0; }
  .opcion { display: flex; gap: 0.6rem; align-items: center; min-height: 2.75rem; }
  .botones { display: flex; justify-content: flex-end; gap: 0.8rem; margin-top: 0.4rem; } .botones .boton { min-height: 3.1rem; }
  .huella { display: grid; gap: 0.6rem; width: 100%; } code { overflow-wrap: anywhere; font-size: 0.95rem; }
</style>
