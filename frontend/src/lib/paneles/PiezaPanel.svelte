<script lang="ts">
  // Una pieza: pide solo lo suyo. Lo que nombra puede haber dejado de existir, y se dice.
  import { di } from '#lib/idioma/idioma.svelte';
  import Icono from '#lib/componentes/Icono.svelte';
  import Camaras from './piezas/Camaras.svelte';
  import Cifra from './piezas/Cifra.svelte';
  import Estados from './piezas/Estados.svelte';
  import Impresion from './piezas/Impresion.svelte';
  import Internet from './piezas/Internet.svelte';
  import Presencia from './piezas/Presencia.svelte';
  import PlanoPieza from './piezas/PlanoPieza.svelte';
  import Puerto from './piezas/Puerto.svelte';
  import { incompleta, nombrePieza, type Pieza } from './tipos';
  let { p, turnos, pared = false }: { p: Pieza; turnos: import('#lib/camaras/turnos.svelte').Turnos; pared?: boolean } = $props();
  const llave = $derived(JSON.stringify([p.camaras, p.equipos, p.metrica, p.horas, p.puerto, p.piso, p.personas]));
</script>

<section class="p {p.tipo}" aria-label={nombrePieza(p)}>
  <h2>{nombrePieza(p)}</h2>
  <div class="cuerpo">
    {#if incompleta(p)}<p class="apunte"><Icono n="info" t={16} /> {di('paneles.faltaElegir')}</p>
    {:else}{#key llave}
      {#if p.tipo === 'camaras'}<Camaras ids={p.camaras ?? []} {turnos} />
      {:else if p.tipo === 'plano'}<PlanoPieza piso={p.piso ?? null} />
      {:else if p.tipo === 'presencia'}<Presencia personas={p.personas} />
      {:else if p.tipo === 'internet'}<Internet />
      {:else if p.tipo === 'estados'}<Estados equipos={p.equipos} enlaces={!pared} />
      {:else if p.tipo === 'atender'}<Estados atender enlaces={!pared} />
      {:else if p.tipo === 'cifra' || p.tipo === 'grafica'}<Cifra clave={p.metrica!} horas={p.horas ?? 24} grafica={p.tipo === 'grafica'} alto={p.alto} />
      {:else if p.tipo === 'puerto'}<Puerto puerto={p.puerto!} />
      {:else if p.tipo === 'impresion'}<Impresion />
      {:else}<p class="apunte"><Icono n="desconocido" t={16} /> {di('paneles.noSeConoce')}</p>{/if}
    {/key}{/if}
  </div>
</section>

<style>
  .p { display: flex; flex-direction: column; height: 100%; padding: 0.8rem 1rem; border: 1px solid var(--filo-fuerte); border-radius: var(--corte); background: #0b0b0e; overflow: hidden; } h2 { flex: none; margin: 0 0 0.4rem; font: 400 0.85rem var(--texto-f); color: var(--t2); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; } .cuerpo { flex: 1; min-height: 0; overflow: auto; } .camaras .cuerpo, .plano .cuerpo { overflow: hidden; }
</style>
