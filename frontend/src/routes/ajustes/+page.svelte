<script lang="ts">
  import { tick } from 'svelte';
  import { di, idioma, type Idioma } from '#lib/idioma/idioma.svelte';
  import type { E } from '#lib/api/cliente';
  import { nivel } from '#lib/estado/nivel.svelte';
  import { sesion } from '#lib/estado/sesion.svelte';
  import { ui } from '#lib/estado/ui.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  import Numero from '#lib/componentes/Numero.svelte';
  import Titulo from '#lib/componentes/Titulo.svelte';
  const p = $derived(sesion.datos!.preferencias);
  const pon = (c: Partial<E['Preferencias']>) => ui.intentar(() => sesion.preferir(c));
  const NIVELES = [['auto', di('ajustes.automatico'), di('ajustes.empiezaBaseSubeSolo')], ['base', di('ajustes.base'), di('ajustes.casaCapasSinTarjeta')], ['plus', di('ajustes.plus'), di('ajustes.masParticulasTransiciones')], ['tresd', '3D', di('ajustes.casaTiempoRealLuz')]] as const;
  const DICHO = { base: di('ajustes.base'), plus: di('ajustes.plus'), tresd: '3D' } as const;
  /** Se ve al instante; se recuerda en la cuenta y, para la entrada, en este aparato. */
  async function hablar(i: Idioma) {
    const antes = idioma.actual;
    let quedo = false;
    await ui.intentar(async () => { quedo = await idioma.cambiar(i); }); // aunque sea el de ahora: cancela otro que venga en camino
    if (!quedo || i === antes) return;
    ui.avisar(di('ajustes.idiomaCambiado'));
    void tick().then(() => document.querySelector<HTMLElement>('.idiomas [aria-checked="true"]')?.focus());
    await ui.intentar(() => sesion.preferir({ idioma: i }));
  }
  let midiendo = $state(false), fps = $state<number | null>(null), p1 = $state<number | null>(null);
  /** Dos segundos de cuadros con algo moviéndose; fuera de aquí no se mide por gusto. */
  function medir() {
    midiendo = true;
    const ms: number[] = [];
    let previo = 0;
    const t0 = performance.now();
    const paso = (t: number) => {
      if (previo) ms.push(t - previo);
      previo = t;
      if (t - t0 < 2000) requestAnimationFrame(paso);
      else { ms.sort((a, b) => b - a); fps = 1000 / (ms.reduce((a, b) => a + b, 0) / ms.length); p1 = 1000 / ms[Math.floor(ms.length / 100)]!; midiendo = false; }
    };
    requestAnimationFrame(paso);
  }
</script>

<Titulo titulo={di('ajustes.apariencia')} nota={di('ajustes.recuerdaCuentaCualquierAparato')} />
<section>
  <h2>{di('ajustes.tema')}</h2>
  <div class="temas" role="radiogroup" aria-label={di('ajustes.tema')}>
    {#each [['oro', di('ajustes.oro'), di('ajustes.negroOroMetalico')], ['marfil', di('ajustes.marfil'), di('ajustes.negroMarfilMismaLuz')]] as [k, t, n] (k)}
      <button role="radio" aria-checked={p.tema === k} data-tema={k} class="tema" onclick={() => pon({ tema: k as 'oro' })}><img src="/marca/sol-{k}.svg" alt="" width="72" height="72" /><span class="cif">128</span><span class="filo-t"></span><span class="dos"><b>{t}</b><small>{n}</small></span></button>
    {/each}
  </div>
</section>
<section>
  <h2>{di('ajustes.idioma')}</h2>
  <div class="niveles idiomas" role="radiogroup" aria-label={di('ajustes.idioma')}>
    {#each [['es', di('ajustes.espanol')], ['en', di('ajustes.ingles')]] as const as [k, t] (k)}<button role="radio" aria-checked={idioma.actual === k} class="op" lang={k} onclick={() => hablar(k)}><b>{t}</b></button>{/each}
  </div>
  <p class="tenue">{di('ajustes.idiomaNota')}</p>
</section>
<section>
  <h2>{di('ajustes.nivelEfectos')}</h2>
  <p class="tenue">{di('ajustes.ahora')} <b>{DICHO[nivel.actual]}</b>{p.nivel === 'auto' && nivel.techo !== 'tresd' ? di('ajustes.seQuedoEn', { nivel: DICHO[nivel.techo] }) : ''}.</p>
  <div class="niveles" role="radiogroup" aria-label={di('ajustes.nivelEfectos')}>
    {#each NIVELES as [k, t, n] (k)}<button role="radio" aria-checked={p.nivel === k} class="op" onclick={() => pon({ nivel: k })}><b>{t}</b><span class="tenue">{n}</span></button>{/each}
  </div>
  <div class="fila">
    <button class="boton" disabled={midiendo} onclick={medir}>{midiendo ? di('ajustes.midiendo') : di('ajustes.medirEsteAparato')}</button>
    {#if p.nivel === 'auto'}<button class="boton" onclick={() => { nivel.olvidarTecho(); ui.avisar(di('ajustes.volveraSubirDemuestra')); }}>{di('ajustes.volverIntentarlo')}</button>{/if}
    {#if fps !== null}<span class="medida"><Numero v={fps} u={di('ajustes.fpsMedia')} /> <Numero v={p1} u={di('ajustes.peor1')} /></span>{/if}
  </div>
</section>
<section>
  <h2>{di('ajustes.movimiento')}</h2>
  <label class="casilla"><input type="checkbox" checked={p.reducirMovimiento} onchange={(e) => pon({ reducirMovimiento: e.currentTarget.checked })} /> {di('ajustes.sinMovimientoNadaAnima')}</label>
  <p class="tenue">{di('ajustes.tuAparatoPideSistema')}</p>
</section>
<section>
  <h2>{di('ajustes.pantallaPared')}</h2>
  <p class="tenue">{di('ajustes.vistaGrandeSinBotones')}</p>
  <a class="boton" href="/pared"><Icono n="pantalla" t={18} /> {di('ajustes.abrirlaAqui')}</a>
</section>

<style>
  section { margin-bottom: 3.2rem; max-width: 72rem; } h2 { margin-bottom: 1rem; } section > p { margin-bottom: 1.2rem; }
  .temas { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 20rem), 1fr)); gap: 1rem; max-width: 52rem; }
  .tema { display: grid; grid-template-columns: auto 1fr; align-items: center; gap: 1rem 1.6rem; padding: 1.6rem; border: 1px solid #2b2824; border-radius: var(--corte); corner-shape: bevel; background: #08080a; text-align: left; cursor: pointer; } .tema[aria-checked='true'] { border-color: var(--metal); }
  .cif { font: 300 3.2rem/1 var(--titulos); color: transparent; background: var(--metal-cifra); background-clip: text; -webkit-background-clip: text; text-align: right; } .filo-t { grid-column: 1 / -1; height: 1px; background: var(--metal-filo); } .dos { grid-column: 1 / -1; display: grid; } .dos b { font: 400 1.2rem var(--titulos); color: #f4efe4; } small { color: #b9b3a5; font-size: 0.85rem; }
  .niveles { display: grid; grid-template-columns: repeat(auto-fit, minmax(14rem, 1fr)); gap: 0.9rem; margin-bottom: 1.3rem; } .op { display: grid; gap: 0.3rem; align-content: start; padding: 1.1rem 1.2rem; border: 1px solid var(--filo-fuerte); border-radius: var(--corte); corner-shape: bevel; background: var(--fondo-1); text-align: left; cursor: pointer; font-size: 0.88rem; } .op b { font: 400 1.15rem var(--titulos); } .op:hover { border-color: var(--hondo); } .op[aria-checked='true'] { border-color: var(--metal); background: var(--velo); }
  .idiomas { max-width: 34rem; }
  .medida { display: inline-flex; gap: 1.6rem; font-size: 1.3rem; }
</style>
