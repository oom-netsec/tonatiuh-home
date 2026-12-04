<script lang="ts">
  // Plantilla de un puerto: el simulacro enseña qué cambiaría antes de pedir el PIN.
  import { di } from '#lib/idioma/idioma.svelte';
  import { untrack } from 'svelte';
  import { page } from '$app/state';
  import { api, Falla, pedir, type E } from '#lib/api/cliente';
  import { curso, ocupa, PLANTILLA } from '#lib/estado/curso.svelte';
  import { enDireccion } from '#lib/estado/direccion';
  import { usar } from '#lib/estado/recurso.svelte';
  import { sesion } from '#lib/estado/sesion.svelte';
  import { vivo } from '#lib/estado/vivo.svelte';
  import { fecha } from '#lib/formato';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Copiar from '#lib/componentes/Copiar.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  import Titulo from '#lib/componentes/Titulo.svelte';
  import PlanPuerto from '#lib/red/PlanPuerto.svelte';
  import { aplicar, sinCerrar } from '#lib/red/pedirPlan';
  import { PLANTILLAS, type Plantilla } from '#lib/red/plantillas';
  import { conSw, deSw, elegido, llave } from '#lib/red/switches';

  const pide = page.url.searchParams, puerto = pide.get('puerto') ?? '', pedida = pide.get('plantilla'), sw = elegido(page.url);
  let plantilla = $state<Plantilla>(PLANTILLAS.find((x) => x === pedida) ?? 'pc');
  const r = usar(llave(`plantillas:${puerto}`, sw), () => pedir(api.GET('/red/switch/puertos/{puerto}/plantillas', { params: { path: { puerto }, query: deSw(sw) } })), 'planes');
  const esta = $derived(r.datos?.plantillas.find((x) => x.id === plantilla));
  let descripcion = $state<string | null>(null), vlan = $state<number | null>(null); // nulos: lo de hoy
  const campo = (id: 'descripcion' | 'vlan') => esta?.campos.find((c) => c.id === id);
  const vale = $derived({ descripcion: descripcion ?? campo('descripcion')?.hoy ?? '', vlan: !campo('vlan') ? null : (vlan ?? (Number(campo('vlan')?.hoy) || (campo('vlan')?.opciones?.[0] ?? null))) });
  const malo = $derived.by(() => { const c = campo('descripcion'); return !!c && (!vale.descripcion || vale.descripcion.length > (c.maximo ?? 64) || (!!c.patron && !new RegExp(c.patron).test(vale.descripcion))); });

  let s = $state.raw<E['Simulacro'] | null>(null), deQue = $state(''), error = $state(''), deVerdad = $state(false), leyendo = $state(false), otro = $state(false);
  // Solo se aplica lo leído en vivo, y cada lectura le pide al switch su configuración: se hace cuando se pide, no al escribir.
  let turno = 0, espera: ReturnType<typeof setTimeout> | undefined;
  const ahora = $derived(JSON.stringify([plantilla, vale]));
  async function simular(leer = false) {
    clearTimeout(espera); // lo que se iba a simular es esto mismo
    const mio = ++turno, que = ahora;
    if (malo || !esta || esta.motivoNo) { s = null; error = ''; leyendo = false; return; }
    if (leer) leyendo = true;
    error = '';
    try {
      const y = await pedir(api.GET('/red/switch/puertos/{puerto}/simulacro', { params: { path: { puerto }, query: { plantilla, descripcion: vale.descripcion || undefined, vlan: vale.vlan ?? undefined, leer: leer || undefined, ...deSw(sw) } } }));
      if (mio === turno) { s = y; deQue = que; }
    } catch (f) { if (mio === turno) { s = null; error = f instanceof Falla ? f.message : di('comun.algoFallo'); deVerdad = f instanceof Falla && f.estado === 403; } } finally { if (mio === turno) leyendo = false; }
  }
  const alDia = $derived(!!s && deQue === ahora && s.huella !== null && !malo);
  const ultima = $derived(r.datos?.ultima ?? null);
  // Al instante por su evento; lo demás, con la lectura.
  let porEvento = $state.raw<E['PlanEstado'] | null>(null);
  $effect(() => vivo.al('plan', (x) => { if (x.puerto === puerto && x.switch === sw) { porEvento = x; if (x.fase === 'en_curso') otro = false; } }));
  $effect(() => { void r.datos; untrack(() => (porEvento = null)); }); // la lectura ya lo trae
  const plan = $derived((curso.filas.find((f) => ocupa(f.cosa) && 'plantilla' in f.cosa && f.cosa.puerto === puerto && f.cosa.switch === sw && f.cosa.fase === 'en_curso')?.cosa as E['PlanEstado'] | undefined) ?? porEvento ?? ultima);
  const abierto = $derived(!!plan && sinCerrar(plan)), urge = $derived(abierto && (plan?.fase === 'fallo' || plan?.fase === 'revisar'));
  const enPlan = $derived(!!plan && (plan.fase === 'en_curso' || urge || (!otro && !plan.cerrado && plan.puede.length > 0)));
  // Al escribir se espera; un simulacro viejo no se puede aplicar mientras llega el nuevo. Solo por lo que se pide: que llegue algo del plan no vuelve a leer el equipo.
  const pedible = $derived(!!esta && !esta.motivoNo && !enPlan);
  $effect(() => { void ahora; const listo = pedible; espera = setTimeout(() => { if (listo) untrack(() => void simular()); }, 350); return () => clearTimeout(espera); });
  function elige(id: Plantilla) { plantilla = id; otro = true; vlan = null; enDireccion({ puerto, plantilla: id }); }
  const DICE = { ya_esta: () => di('red.yaEsta'), cambia: () => di('red.cambia'), no_se_sabe: () => di('red.noSeSabe') };
  const grupos = $derived(s ? (['tonatiuh', 'a_mano'] as const).map((hace) => ({ hace, l: s!.renglones.filter((x) => x.hace === hace).sort((a, b) => Number(a.estado === 'ya_esta') - Number(b.estado === 'ya_esta')) })).filter((g) => g.l.length) : []);
  const nadaSuyo = $derived(!!s && !s.renglones.some((x) => x.hace === 'tonatiuh' && x.id !== 'prender' && x.estado !== 'ya_esta')), todoEsta = $derived(!!s && s.renglones.every((x) => x.estado === 'ya_esta'));
</script>

<Titulo titulo={di('red.plantillaEn', { puerto })} nota={di('red.plantillaNota')}>
  {#snippet acciones()}<a class="boton" href={conSw('/red/switch', { puerto }, sw)}><Icono n="atras" t={18} /> {puerto}</a>{/snippet}
</Titulo>
<Cargar {r} forma="tabla">
  {#snippet children(d)}
    {#if enPlan && plan}
      <section>
        <div class="cabeza"><h2>{PLANTILLA[plan.plantilla]()}</h2>{#if plan.fase !== 'en_curso' && !urge}<button class="boton chico" onclick={() => (otro = true)}>{di('red.otroSimulacro')}</button>{/if}</div>
        <PlanPuerto p={plan} />
      </section>
    {:else}
      <div class="fila elige" role="group" aria-label={di('red.plantilla')}>{#each d.plantillas as x (x.id)}<button class="boton" aria-pressed={plantilla === x.id} onclick={() => elige(x.id)}>{x.nombre}</button>{/each}{#if plan && otro && !plan.cerrado && plan.puede.length}<button class="boton plano" onclick={() => (otro = false)}>{di('red.verAplicado')}</button>{/if}</div>
      {#if esta?.motivoNo}<p class="apunte"><Icono n="candado" t={16} /> {esta.motivoNo}</p>
      {:else if esta}
        <form class="campos" onsubmit={(e) => { e.preventDefault(); void simular(); }}>
          {#each esta.campos as c (c.id)}
            {#if c.id === 'descripcion'}<label class="etiqueta">{di('red.descripcion')}<input class="campo" value={vale.descripcion} oninput={(e) => (descripcion = e.currentTarget.value)} maxlength={c.maximo ?? 64} aria-invalid={malo} aria-describedby="ayuda-des" autocomplete="off" spellcheck="false" /><span id="ayuda-des">{di('red.hasta64CaracteresSin')}</span></label>
            {:else}<label class="etiqueta">VLAN<select class="campo" value={String(vale.vlan)} onchange={(e) => (vlan = Number(e.currentTarget.value))}>{#each c.opciones ?? [] as o (o)}<option value={String(o)}>{o}</option>{/each}</select></label>{#if vlan === null && !Number(c.hoy) && vale.vlan !== null}<p class="apunte">{di('red.vlanPorOmision', { vlan: vale.vlan })}</p>{/if}{/if}
          {/each}
        </form>
        <div class="cabeza"><h2>{di('red.simulacro')}</h2>{#if s}<p class="tenue">{s.leido ? (s.origen === 'ahora' ? di('red.leidoAhora', { leido: fecha(s.leido) }) : di('red.leidoRespaldo', { leido: fecha(s.leido) })) : di('red.sinLeer')}</p>{/if}
            {#if sesion.puede('aplicarPlan')}<button class="boton chico" class:principal={!!s && s.huella === null} disabled={leyendo || malo} onclick={() => simular(true)}><Icono n="buscar" t={16} /> {leyendo ? di('red.leyendo') : di('red.leerAhora')}</button>{/if}</div>
        {#if error}<p class="t-aviso apunte" role="alert"><Icono n={deVerdad ? 'candado' : 'aviso'} t={16} /> <span>{error}{#if deVerdad}. {di('red.noReconozcoNota')}{:else} <button class="enlace" onclick={() => simular()}>{di('comun.reintentar')}</button>{/if}</span></p>{/if}
        {#if s && s.plantilla === plantilla && !malo}
          <ul class="avisos-s">{#each s.avisos as a, i (i)}<li class:fuerte={/\.(energia|corta)$/.test(s.textos?.[`avisos.${i}`]?.clave ?? '')}><Icono n="aviso" t={16} /> {a}</li>{/each}</ul>
          {#each grupos as g (g.hace)}
            <h3>{g.hace === 'tonatiuh' ? di('red.loHaceTonatiuh') : di('red.loCopiasTu')}</h3>
            <div class="tabla-caja"><table class="tabla fichas">
              <thead><tr><th>{di('red.renglon')}</th><th>{di('red.antes')}</th><th>{di('red.despues')}</th><th>{di('red.estado')}</th></tr></thead>
              <tbody>{#each g.l as x (x.id)}<tr class:calma={x.estado === 'ya_esta'}>
                <td class="principal">{x.que}{#if x.id === 'prender' && x.estado === 'cambia'}<small>{di('red.prenderAlFinal')}</small>{/if}</td><td data-e={di('red.antes')}><code>{x.antes ?? (x.estado === 'no_se_sabe' ? di('red.noSeSabe') : '—')}</code></td><td data-e={di('red.despues')}><code>{x.despues}</code></td>
                <td data-e={di('red.estado')}><span class="como"><Icono n={x.estado === 'ya_esta' ? 'ok' : x.estado === 'cambia' ? 'flecha' : 'desconocido'} t={16} /> {(DICE[x.estado] ?? DICE.no_se_sabe)()}{#if x.motivo}<small>{x.motivo}</small>{/if}</span></td>
              </tr>{/each}</tbody>
            </table></div>
            {#if g.hace === 'a_mano'}{#if s.copiar.length}<p class="tenue pega">{di('red.pegaYLee')}</p><Copiar texto={s.copiar.join('\n')} nombre={di('red.loCopiasTu')} /><details class="plegable"><summary>{di('red.comoRegresar')}</summary><Copiar texto={s.inverso.join('\n')} nombre={di('red.comoRegresar')} /></details>{:else}<p class="t-ok">{di('red.nadaQuePegar')}</p>{/if}{/if}
          {/each}
          {#if sesion.puede('aplicarPlan')}
            <div class="aplica"><button class="boton principal" disabled={!alDia || todoEsta || abierto || !!curso.motivo} aria-describedby="por-que-aplica" onclick={() => s && aplicar(s, { descripcion: vale.descripcion || null, vlan: vale.vlan }, () => void simular(), sw)}>{di('red.aplicar')}</button>
              <p class="apunte" id="por-que-aplica">{curso.motivo ?? (abierto ? di('red.planSinCerrar') : s.huella === null ? di('red.noSeSabeBastante') : todoEsta ? di('red.todoEsta') : nadaSuyo ? di('red.nadaSuyo') : di('red.aplicaSoloTonatiuh'))}</p></div>
          {/if}
        {:else if malo}<p class="apunte" role="status"><Icono n="aviso" t={16} /> {di('red.ponDescripcion')}</p>{:else if !error}<p class="vacio">{di('comun.leyendo')}</p>{/if}
      {/if}
    {/if}
  {/snippet}
</Cargar>

<style>
  .pega { margin-top: 0.9rem; } .elige { margin-bottom: 1.6rem; } .campos { display: flex; flex-wrap: wrap; align-items: flex-start; gap: 1rem 1.6rem; margin-bottom: 1.8rem; } .campos label { flex: 1 1 16rem; max-width: 26rem; }
  .cabeza { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem 1.2rem; margin-bottom: 0.8rem; } .cabeza h2, .cabeza p { margin: 0; }
  .avisos-s { margin: 0 0 1.6rem; display: grid; gap: 0.4rem; } .avisos-s li { display: flex; gap: 0.6rem; align-items: flex-start; color: var(--t2); } .avisos-s .fuerte { padding: 0.7rem 0.9rem; border: 1px solid #6b352d; color: #ffb3a5; }
  h3 { margin: 2rem 0 0.6rem; } code { font: 400 0.85rem var(--mono); overflow-wrap: anywhere; } .como { display: inline-flex; flex-wrap: wrap; align-items: center; gap: 0.2rem 0.5rem; } small { display: block; flex-basis: 100%; color: var(--t3); font-size: 0.8rem; font-weight: 400; } .calma td { color: var(--t3); }
  .aplica { display: flex; flex-wrap: wrap; align-items: center; gap: 0.8rem 1.4rem; margin: 2.2rem 0; } .aplica p { margin: 0; flex: 1 1 18rem; }
</style>
