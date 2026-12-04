<script lang="ts">
  // Un plan aplicado: renglón por renglón cómo quedó, qué falta pegar, y qué se puede ahora.
  import { di } from '#lib/idioma/idioma.svelte';
  import type { E } from '#lib/api/cliente';
  import { curso, pasoDe } from '#lib/estado/curso.svelte';
  import { sesion } from '#lib/estado/sesion.svelte';
  import { ui } from '#lib/estado/ui.svelte';
  import { momento } from '#lib/formato';
  import Copiar from '#lib/componentes/Copiar.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  import { comprobar, darPorBueno, deshacer, prender, regresar } from './pedirPlan';
  let { p }: { p: E['PlanEstado'] } = $props();
  type R = E['RenglonPlan'];
  const COMO: Record<R['resultado'], { icono: string; dice: () => string; clase: string }> = {
    quedo: { icono: 'ok', dice: () => di('red.quedo'), clase: 't-ok' }, pendiente: { icono: 'reloj', dice: () => di('red.pendiente'), clase: 'tenue' }, no_quedo: { icono: 'caido', dice: () => di('red.noQuedo'), clase: 't-caido' },
    se_deshizo: { icono: 'atras', dice: () => di('red.seDeshizo'), clase: 't-aviso' }, falta: { icono: 'aviso', dice: () => di('red.falta'), clase: 't-aviso' }, distinto: { icono: 'aviso', dice: () => di('red.distinto'), clase: 't-aviso' }, no_se_sabe: { icono: 'desconocido', dice: () => di('red.noSeSabe'), clase: 'tenue' },
  };
  const RARO = COMO.no_se_sabe; // uno que aún no se conoce
  const corre = $derived(p.fase === 'en_curso');
  const faltan = $derived(p.renglones.filter((r) => r.hace === 'a_mano' && r.resultado !== 'quedo').map((r) => r.que));
  const porPrender = $derived(p.renglones.some((r) => r.id === 'prender' && r.resultado === 'pendiente'));
  const malo = $derived(p.fase === 'fallo' || p.fase === 'revisar');
  const no = (que: E['PlanEstado']['noPuede'][number]['que']) => p.noPuede.find((x) => x.que === que);
  // Solo lo detiene que falte comprobar lo pegado: se puede de todos modos, con su aviso.
  const aPesar = $derived(no('prender')?.textos?.motivo?.clave === 'error.plan.falta_comprobar' && p.fase === 'hecha' && porPrender);
  const manda = $derived(sesion.puede('aplicarPlan'));
  let leyendo = $state(false);
  async function revisa() { leyendo = true; await ui.intentar(() => comprobar(p)); leyendo = false; }
  const FASE: Record<string, readonly [string, string]> = { en_curso: ['reloj', 'tenue'], hecha: ['ok', 't-ok'], deshecha: ['aviso', 't-aviso'], fallo: ['caido', 't-caido'], revisar: ['aviso', 't-aviso'] };
  const fase = $derived(Object.hasOwn(FASE, p.fase) ? FASE[p.fase]! : (['aviso', 't-aviso'] as const)); // una que aún no se conoce pide atención, no tranquiliza
</script>

<p class="fase {fase[1]}" class:fuerte={malo && !p.cerrado} role={malo ? 'status' : undefined}><Icono n={fase[0]} t={20} /> <b>{corre ? pasoDe(p) || di('red.aplicando') : p.detalle}</b> <span class="tenue">{momento(p.inicio)}{p.quien ? ` · ${p.quien}` : ''}</span></p>
{#if p.cerrado}<p class="apunte"><Icono n="ok" t={16} /> {di('red.dadoPorBueno', { cuando: momento(p.cerrado) })}</p>{/if}
<div class="tabla-caja"><table class="tabla fichas">
  <thead><tr><th>{di('red.renglon')}</th><th>{di('red.loHace')}</th><th>{di('red.antes')}</th><th>{di('red.despues')}</th><th>{di('red.comoQuedo')}</th></tr></thead>
  <tbody>{#each p.renglones as r (r.id)}{@const c = COMO[r.resultado] ?? RARO}{@const va = corre && p.renglon === r.id}<tr class:va>
    <td class="principal">{r.que}</td><td data-e={di('red.loHace')}>{r.hace === 'tonatiuh' ? di('red.tonatiuh') : di('red.tu')}</td>
    <td data-e={di('red.antes')}><code>{r.antes ?? '—'}</code></td><td data-e={di('red.despues')}><code>{r.despues}</code></td>
    <td data-e={di('red.comoQuedo')}><span class="como {c.clase}"><Icono n={va ? 'reloj' : c.icono} t={16} /> {va ? di('red.aplicando') : c.dice()}{#if r.leido}<small>{di('red.hay', { leido: r.leido })}</small>{/if}{#if r.cuando}<small>{momento(r.cuando)}</small>{/if}</span></td>
  </tr>{/each}</tbody>
</table></div>

{#if p.copiar.length && !corre}
  <h3>{di('red.faltaPegar')}</h3>
  <p class="tenue">{di('red.pegaEnSwitch')}</p>
  <Copiar texto={p.copiar.join('\n')} nombre={di('red.faltaPegar')} />
{/if}
{#if manda && !corre && !p.cerrado}
  <div class="hacer">
    {#each ['comprobar', 'prender', 'deshacer'] as const as que (que)}
      {@const n = no(que)}
      {@const si = p.puede.includes(que)}
      {#if si || (n && !malo)}<div>
        {#if que === 'comprobar'}<button class="boton" class:principal={si && faltan.length > 0} disabled={!si || leyendo} onclick={revisa} aria-describedby="no-{que}"><Icono n="buscar" t={18} /> {leyendo ? di('red.leyendo') : di('red.comprobar')}</button>
        {:else if que === 'prender'}<button class="boton" class:principal={si} class:peligro={!si && aPesar} disabled={(!si && !aPesar) || !!curso.motivo} onclick={() => prender(p, !si, faltan)} aria-describedby="no-{que}">{!si && aPesar ? di('red.prenderDeTodosModos') : di('red.prenderPuerto')}</button>
        {:else}<button class="boton peligro" disabled={!si || !!curso.motivo} onclick={() => deshacer(p)} aria-describedby="no-{que}"><Icono n="atras" t={18} /> {di('red.deshacer')}</button>{/if}
        <p class="apunte" id="no-{que}">{n ? n.motivo : curso.motivo ?? ''}</p>
      </div>{/if}
    {/each}
    {#if p.puede.includes('regresar')}<div><button class="boton peligro" disabled={!!curso.motivo} onclick={() => regresar(p)}><Icono n="atras" t={18} /> {di('red.regresar')}</button><p class="apunte">{di('red.regresaMirando')}</p></div>{/if}
    {#if p.puede.includes('darPorBueno')}<div><button class="boton" onclick={() => darPorBueno(p)}><Icono n="ok" t={18} /> {di('red.darPorBueno')}</button><p class="apunte">{di('red.darPorBuenoNota')}</p></div>{/if}
  </div>
{/if}
{#if p.inverso.length && !corre}
  <details class="plegable"><summary>{di('red.regresarPegado')}</summary><p class="tenue">{di('red.regresarPegadoNota')}</p><Copiar texto={p.inverso.join('\n')} nombre={di('red.regresarPegado')} /></details>
{/if}

<style>
  .fase { display: flex; flex-wrap: wrap; align-items: center; gap: 0.6rem; margin: 0 0 1rem; } .fuerte { padding: 0.8rem 1rem; border: 1px solid #6b352d; } .fase b { font-weight: 500; color: var(--t1); } .fase .tenue { font-size: 0.85rem; }
  code { font: 400 0.85rem var(--mono); overflow-wrap: anywhere; } .como { display: inline-flex; flex-wrap: wrap; align-items: center; gap: 0.2rem 0.5rem; } small { flex-basis: 100%; color: var(--t3); font-size: 0.8rem; } .va td { background: var(--velo); }
  h3 { margin: 2rem 0 0.5rem; } .hacer { display: flex; flex-wrap: wrap; gap: 1rem 1.6rem; margin: 1.6rem 0; } .hacer > div { max-width: 20rem; } details { margin-top: 1rem; }
</style>
