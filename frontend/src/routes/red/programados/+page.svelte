<script lang="ts">
  // Cambios programados de un puerto: próximos y hechos. La hora es la de la casa; `siguiente` la calcula el núcleo.
  import { di, REGION, idioma } from '#lib/idioma/idioma.svelte';
  import { untrack } from 'svelte';
  import { page } from '$app/state';
  import { api, Falla, pedir, type E } from '#lib/api/cliente';
  import { ACCION } from '#lib/estado/curso.svelte';
  import { usar } from '#lib/estado/recurso.svelte';
  import { usarSwitch, usarSwitches } from '#lib/estado/lecturas';
  import { sesion } from '#lib/estado/sesion.svelte';
  import { ui } from '#lib/estado/ui.svelte';
  import { hace } from '#lib/formato';
  import Cargar from '#lib/componentes/Cargar.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  import Titulo from '#lib/componentes/Titulo.svelte';
  import Corridas from '#lib/red/Corridas.svelte';
  import { COMO_SALIO, DIAS, diceCuando as dice, nombreDia } from '#lib/red/programados';
  import ElegirSwitch from '#lib/red/ElegirSwitch.svelte';
  import { deSw, elegido, enPuerto, llave } from '#lib/red/switches';

  type P = E['Programada'];
  const r = usar('programadas', () => pedir(api.GET('/programadas')), 'programadas'), este = elegido(page.url), disp = usar(llave('acciones', este), () => pedir(api.GET('/acciones', { params: { query: deSw(este) } })), 'switch'), sw = usarSwitch(este), lista = usarSwitches();
  /** Otro switch se dice por su nombre delante del puerto; el principal, como siempre. */
  const dondeEs = (puerto: string, clave?: string) => enPuerto(puerto, clave ? (lista.datos?.find((x) => x.clave === clave)?.nombre ?? clave) : undefined);
  const manda = $derived(sesion.puede('programar'));
  const activas = $derived((r.datos?.datos ?? []).filter((p) => p.activa).sort((a, b) => (a.siguiente ?? '9').localeCompare(b.siguiente ?? '9'))), hechas = $derived((r.datos?.datos ?? []).filter((p) => !p.activa && !p.porConfirmar)), porConfirmar = $derived((r.datos?.datos ?? []).filter((p) => p.porConfirmar));
  const aqui = Intl.DateTimeFormat().resolvedOptions().timeZone;
  /** En la zona de la casa; si no es la de este aparato, lo dice. */
  const enZona = (c: string, z: string) => new Intl.DateTimeFormat(REGION[idioma.actual], { weekday: 'long', day: 'numeric', month: 'long', hour: '2-digit', minute: '2-digit', hourCycle: 'h23', timeZone: z, ...(z === aqui ? {} : { timeZoneName: 'short' }) }).format(new Date(c));

  const que = (p: P) => di('comun.accionEn', { accion: ACCION[p.accion], puerto: dondeEs(p.puerto, p.switch) }) + (p.valor ? `: ${p.valor}` : '');
  /** 1.16: una importada con aviso corre solo cuando el dueño la confirma, con PIN y «Entiendo». */
  const confirma = (p: P) => (ui.pin = { titulo: di('red.confirmarTitulo', { que: que(p) }), texto: `${dice(p.cuando, p.zona)}. ${di('red.porConfirmarNota')}`, boton: di('red.confirmar'), aviso: p.aviso ?? undefined, peligro: !!p.aviso,
    hacer: async (pin, confirmado) => { await pedir(api.POST('/programadas/{programada}/confirmar', { params: { header: { 'X-Pin': pin }, path: { programada: p.id } }, body: { confirmado } })); await r.cargar(); ui.avisar(di('red.yaProgramado')); } });
  const cancela = (p: P) => (ui.confirma = { titulo: di('red.cancelarProgramado'), texto: di('red.cancelaNota', { que: que(p) }), boton: di('red.cancelarProgramado'), peligro: false, hacer: async () => { await pedir(api.DELETE('/programadas/{programada}', { params: { path: { programada: p.id } } })); await r.cargar(); } });

  // --- Crear
  let abierto = $state(page.url.searchParams.has('puerto')), puerto = $state(page.url.searchParams.get('puerto') ?? ''), accion = $state<P['accion'] | ''>(''), valor = $state(''), tipo = $state<'una' | 'semanal'>('una'), fecha = $state(''), hora = $state(''), dias = $state<(typeof DIAS)[number][]>([]);
  const puertos = $derived((disp.datos ?? []).filter((d) => d.puerto !== null)), de = $derived(puertos.find((d) => d.puerto === puerto));
  const acciones = $derived((de?.programables ?? []) as P['accion'][]), pideValor = $derived(accion === 'descripcion' || accion === 'vlan');
  $effect(() => { if (accion && !acciones.includes(accion)) accion = ''; });
  const valorBien = $derived(!pideValor || (accion === 'vlan' ? !!valor : /^[\x20-\x7e]{0,64}$/.test(valor)));
  const lleno = $derived(!!puerto && !!accion && /^\d\d:\d\d$/.test(hora) && (tipo === 'una' ? !!fecha : dias.length > 0) && valorBien);
  const cuando = $derived<P['cuando']>(tipo === 'una' ? { tipo, fecha, hora } : { tipo, hora, dias: DIAS.filter((d) => dias.includes(d)) });
  const clave = $derived(lleno ? JSON.stringify([puerto, accion, pideValor ? valor : null, cuando]) : '');
  let sim = $state.raw<{ clave: string; siguientes: string[]; aviso: string | null; motivoNo: string | null } | null>(null), error = $state('');
  let turno = 0;
  $effect(() => {
    const k = clave, mio = ++turno;
    error = '';
    if (!k) { sim = null; return; }
    const t = setTimeout(() => untrack(async () => {
      try {
        const x = await pedir(api.GET('/programadas/simular', { params: { query: { accion: accion as P['accion'], puerto, valor: pideValor ? valor : undefined, tipo, fecha: tipo === 'una' ? fecha : undefined, hora, dias: tipo === 'semanal' ? cuando.dias!.join(',') : undefined, ...deSw(este) } } }));
        if (mio === turno) sim = { ...x, clave: k };
      } catch (f) { if (mio === turno) { sim = null; error = f instanceof Falla ? f.message : di('comun.algoFallo'); } }
    }), 350);
    return () => clearTimeout(t);
  });
  const listo = $derived(!!sim && sim.clave === clave && !sim.motivoNo && sim.siguientes.length > 0);
  function programa(ev: SubmitEvent) {
    ev.preventDefault();
    if (!listo || !accion) return;
    const a = accion, cuerpo = { accion: a, puerto, valor: pideValor ? valor : null, cuando, ...deSw(este) };
    ui.pin = {
      titulo: di('red.programarTitulo', { que: di('comun.accionEn', { accion: ACCION[a], puerto: dondeEs(puerto, este) }) + (cuerpo.valor ? `: ${cuerpo.valor}` : '') }), texto: `${dice(cuando, r.datos?.zona ?? '')}. ${di('red.programaNota')}`, boton: di('red.programar'), aviso: sim?.aviso, peligro: !!sim?.aviso,
      hacer: async (pin, confirmado) => { await pedir(api.POST('/programadas', { params: { header: { 'X-Pin': pin } }, body: { ...cuerpo, confirmado } })); abierto = false; accion = ''; valor = fecha = hora = ''; dias = []; await r.cargar(); ui.avisar(di('red.yaProgramado')); },
    };
  }
</script>

{#snippet salio(c: E['CorridaProgramada'], z: string)}{@const x = COMO_SALIO[c.resultado] ?? COMO_SALIO.no_se_hizo}<span class="como {x.clase}"><Icono n={x.icono} t={16} /> {x.dice()}{#if c.motivo && c.resultado !== 'hecha'}: {c.motivo}{/if} <small>{enZona(c.tocaba, z)}</small></span>{/snippet}

<Titulo titulo={di('red.programados')} nota={di('red.programadosNota')}>
  {#snippet acciones()}{#if manda}<button class="boton" aria-expanded={abierto} onclick={() => (abierto = !abierto)}><Icono n="reloj" t={18} /> {di('red.programar')}</button>{/if}{/snippet}
</Titulo>
<ElegirSwitch />

{#if manda && abierto}
  <form class="nuevo" onsubmit={programa} aria-label={di('red.programar')}>
    <label class="etiqueta">{di('red.puerto2')}<select class="campo" bind:value={puerto} required><option value="">—</option>{#each puertos as d (d.puerto)}<option value={d.puerto}>{d.puerto}{sw.datos?.puertos.find((p) => p.puerto === d.puerto)?.descripcion ? `, ${sw.datos.puertos.find((p) => p.puerto === d.puerto)!.descripcion}` : ''}</option>{/each}</select></label>
    <label class="etiqueta">{di('red.queHace')}<select class="campo" bind:value={accion} disabled={!acciones.length} required><option value="">—</option>{#each acciones as a (a)}<option value={a}>{ACCION[a]}</option>{/each}</select></label>
    {#if accion === 'vlan'}<label class="etiqueta">VLAN<select class="campo" bind:value={valor}><option value="">—</option>{#each sw.datos?.vlans ?? [] as v (v)}<option>{v}</option>{/each}</select></label>
    {:else if accion === 'descripcion'}<label class="etiqueta">{di('red.descripcion')}<input class="campo" bind:value={valor} maxlength="64" autocomplete="off" aria-invalid={!valorBien} /><span>{di('red.hasta64CaracteresSin')}</span></label>{/if}
    <fieldset><legend>{di('red.cuando2')}</legend><div class="fila"><label class="casilla"><input type="radio" bind:group={tipo} value="una" /> {di('red.soloUnaVez')}</label><label class="casilla"><input type="radio" bind:group={tipo} value="semanal" /> {di('red.cadaSemana2')}</label></div></fieldset>
    {#if tipo === 'una'}<label class="etiqueta">{di('red.dia')}<input class="campo" type="date" bind:value={fecha} required /></label>
    {:else}<fieldset><legend>{di('red.dias')}</legend><div class="fila dias">{#each DIAS as d (d)}<label class="casilla"><input type="checkbox" bind:group={dias} value={d} /> {nombreDia(d)}</label>{/each}</div></fieldset>{/if}
    <label class="etiqueta">{di('red.hora')}<input class="campo" type="time" bind:value={hora} required /><span>{di('red.horaCasa', { zona: r.datos?.zona ?? '' })}</span></label>
    <div class="sim" role="status">
      {#if de?.noProgramable && !acciones.length}<p class="apunte"><Icono n="candado" t={16} /> {de.noProgramable}</p>
      {:else if error}<p class="t-aviso">{error}</p>
      {:else if sim && sim.clave === clave}
        {#if sim.motivoNo}<p class="apunte"><Icono n="candado" t={16} /> {sim.motivoNo}</p>{/if}
        {#if sim.siguientes.length}<p>{di('red.leToca')} <b>{enZona(sim.siguientes[0]!, r.datos?.zona ?? 'UTC')}</b></p>{#if sim.siguientes.length > 1}<ul class="tenue">{#each sim.siguientes.slice(1) as s (s)}<li>{enZona(s, r.datos?.zona ?? 'UTC')}</li>{/each}</ul>{/if}{:else}<p class="t-aviso">{di('red.noLeToca')}</p>{/if}
        {#if sim.aviso}<p class="apunte fuerte"><Icono n="aviso" t={16} /> {sim.aviso}</p>{/if}
      {/if}
    </div>
    <div class="fila"><button class="boton principal" disabled={!listo}>{di('red.programar')}</button><button type="button" class="boton plano" onclick={() => (abierto = false)}>{di('comun.cancelar')}</button></div>
  </form>
{/if}

<Cargar {r} forma="tabla">
  {#snippet children(d)}
    {#if porConfirmar.length}<section aria-labelledby="h-por-confirmar"><h2 id="h-por-confirmar">{di('red.porConfirmar')}</h2><p class="tenue">{di('red.porConfirmarNota')}</p>
      <ul class="lista">{#each porConfirmar as p (p.id)}<li>
        <div class="cab"><b class="crece">{que(p)}</b><span class="tenue">{dice(p.cuando, p.zona)}</span>{#if manda}<button class="boton chico" onclick={() => confirma(p)}>{di('red.confirmar')}<span class="solo-lector">: {que(p)}</span></button>{/if}</div>
        {#if p.aviso}<p class="apunte fuerte"><Icono n="aviso" t={16} /> {p.aviso}</p>{/if}
      </li>{/each}</ul>
    </section>{/if}
    <section aria-labelledby="h-proximos"><h2 id="h-proximos">{di('red.proximos')}</h2>
      {#if !activas.length}<p class="vacio">{di('red.nadaProgramado')}</p>{/if}
      <ul class="lista">{#each activas as p (p.id)}<li>
        <div class="cab"><b class="crece">{que(p)}</b><span>{p.siguiente ? enZona(p.siguiente, p.zona) : di('red.sinSiguiente')}</span>{#if manda}<button class="boton chico plano" onclick={() => cancela(p)}>{di('red.cancelarProgramado')}<span class="solo-lector">: {que(p)}</span></button>{/if}</div>
        <p class="tenue">{dice(p.cuando, p.zona)} · {di('red.laProgramo', { quien: p.quien, hace: hace(p.creada) })}</p>
        {#if p.motivoNo}<p class="apunte"><Icono n="aviso" t={16} /> {di('red.hoyNoSePodria', { motivo: p.motivoNo })}</p>{/if}
        {#if p.ultima}<p>{di('red.laUltima')} {@render salio(p.ultima, p.zona)}</p>{/if}
        <Corridas id={p.id} zona={p.zona} />
      </li>{/each}</ul>
    </section>
    {#if hechas.length}<section><h2>{di('red.terminados')}</h2><ul class="lista">{#each hechas as p (p.id)}<li>
      <div class="cab"><b class="crece">{que(p)}</b>{#if p.cancelada}<span class="tenue">{di('red.canceladaPor', { quien: p.cancelada.quien, cuando: enZona(p.cancelada.cuando, p.zona) })}</span>{/if}</div>
      <p class="tenue">{dice(p.cuando, p.zona)} · {di('red.laProgramo', { quien: p.quien, hace: hace(p.creada) })}</p>
      {#if p.ultima}<p>{@render salio(p.ultima, p.zona)}</p>{:else if !p.cancelada}<p class="apunte"><Icono n="desconocido" t={16} /> {di('red.sinCorrer')}</p>{/if}
      <Corridas id={p.id} zona={p.zona} />
    </li>{/each}</ul></section>{/if}
    <p class="muy-tenue">{di('red.cabenActivas', { n: activas.length, maximo: d.maximo })}</p>
  {/snippet}
</Cargar>

<style>
  .nuevo { display: flex; flex-wrap: wrap; align-items: flex-start; gap: 1rem 1.6rem; margin-bottom: 2.6rem; padding: 1.4rem; border: 1px solid var(--filo-fuerte); } .nuevo > .etiqueta { flex: 1 1 14rem; max-width: 24rem; } fieldset { flex: 1 1 100%; margin: 0; padding: 0; border: 0; } legend { color: var(--t2); font-size: 0.85rem; } .dias { gap: 0.2rem 1.2rem; } .casilla { text-transform: none; } .sim, .nuevo > .fila { flex: 1 1 100%; } .sim { min-height: 1.6rem; } .sim p { margin: 0.3rem 0; } .sim ul { margin: 0.2rem 0; } .fuerte { color: #ffb3a5; }
  section { margin-bottom: 3rem; } h2 { margin-bottom: 0.6rem; } .lista li { padding: 1rem 0; border-bottom: 1px solid var(--filo); } .cab { display: flex; flex-wrap: wrap; align-items: center; gap: 0.3rem 1.2rem; } .cab b { font-weight: 500; } .lista p { margin: 0.3rem 0; } .como { display: inline-flex; flex-wrap: wrap; align-items: center; gap: 0.2rem 0.5rem; } small { color: var(--t3); }
  @media (max-width: 700px) { .cab .crece { flex-basis: 100%; } }
</style>
