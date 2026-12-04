<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import { api, pedir } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  import { sesion } from '#lib/estado/sesion.svelte';
  import { fecha } from '#lib/formato';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Numero from '#lib/componentes/Numero.svelte';
  import Titulo from '#lib/componentes/Titulo.svelte';
  const r = usar('acerca', () => pedir(api.GET('/ajustes/acerca')));
  const tema = $derived(sesion.datos?.preferencias.tema ?? 'oro');
</script>

<Titulo titulo={di('ajustes.acerca')} />
<div class="dos">
  <img src="/marca/sol-{tema}.svg" alt="" width="260" height="260" />
  <div>
    <img class="palabra" src="/marca/tonatiuh-palabra-{tema}.svg" alt={di('ajustes.tonatiuh')} />
    <Cargar {r} forma="cifras">{#snippet children(a)}
      <dl class="cifras"><div><dt>{di('ajustes.memoriaPlataforma')}</dt><dd><Numero v={a.memoriaMb} u="MB" metal /></dd></div><div><dt>{di('ajustes.procesador')}</dt><dd><Numero v={a.cpuPct} d={1} u="%" /></dd></div></dl>
      <dl class="datos"><div><dt>{di('ajustes.version')}</dt><dd class="mono">{a.version}</dd></div><div><dt>{di('ajustes.construida')}</dt><dd class="mono">{a.commit}</dd></div><div><dt>{di('ajustes.contrato')}</dt><dd class="mono">{a.contrato}</dd></div>{#if a.desde}<div><dt>{di('ajustes.correDesde')}</dt><dd>{fecha(a.desde)}</dd></div>{/if}</dl>
      <!-- Lo que dejó dicho la laptop; Release lo escribe sin traducir. Aquí no se instala nada. -->
      {#if !a.disponible}<p class="tenue laptop">{di('ajustes.laptopNada')}</p>
      {:else if !a.disponible.nueva}<p class="tenue laptop">{di('ajustes.laptopNoMasNueva', { version: a.disponible.version })}</p>
      {:else}{@const v = a.disponible}
        <section class="nueva" aria-labelledby="h-nueva">
          <h2 id="h-nueva">{di('ajustes.hayVersionNueva')}</h2>
          <p class="cifra-v mono">{v.version}</p>
          <p class="tenue">{di('ajustes.listaEnLaptop', { fecha: fecha(v.preparada), commit: v.commit, contrato: v.contrato })}</p>
          {#if v.cambios.length}<h3 id="h-cambios">{di('ajustes.queCambia')}</h3><ul aria-labelledby="h-cambios" lang="es">{#each v.cambios as c, i (i)}<li>{c}</li>{/each}</ul>{/if}
          {#if v.pasos.length}<h3 id="h-pasos">{di('ajustes.pasosAMano')}</h3><ol aria-labelledby="h-pasos" lang="es">{#each v.pasos as c, i (i)}<li>{c}</li>{/each}</ol>{/if}
          <p class="laptop">{di('ajustes.seInstalaLaptop')}</p>
        </section>
      {/if}
    {/snippet}</Cargar>
    <p class="tenue">{di('ajustes.letrasOxaniumInterJetbrains')}</p>
  </div>
</div>

<style>
  .dos { display: grid; grid-template-columns: auto minmax(0, 40rem); gap: 2rem clamp(2rem, 6vw, 7rem); align-items: center; padding: 2rem 0; } .palabra { width: min(22rem, 100%); margin-bottom: 2rem; }
  .cifras { display: flex; gap: 3rem; align-items: flex-end; margin: 0 0 1.4rem; } dt { color: var(--t2); font-size: 0.88rem; } dd { margin: 0; } .cifras dd { display: flex; font-size: 1.8rem; line-height: 1.2; } .cifras div:first-child dd { font-size: 3.2rem; font-weight: 300; line-height: 1.1; } .datos div { display: flex; justify-content: space-between; padding: 0.7rem 0; border-bottom: 1px solid var(--filo); }
  .laptop { margin-top: 1.4rem; } .nueva { margin-top: 2rem; padding: 1.4rem 1.6rem; border: 1px solid var(--metal); border-radius: var(--corte); corner-shape: bevel; background: var(--velo); } .nueva h2 { margin-bottom: 0.4rem; } .nueva h3 { margin: 1.2rem 0 0.4rem; font-size: 1rem; } .nueva ul, .nueva ol { margin: 0; padding-left: 1.3rem; display: grid; gap: 0.35rem; } .cifra-v { font-size: 2rem; margin: 0 0 0.3rem; }
  @media (max-width: 800px) { .dos { grid-template-columns: minmax(0, 1fr); } .dos > img { width: 9rem; height: 9rem; } }
</style>
