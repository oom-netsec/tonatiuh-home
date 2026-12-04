<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import { page } from '$app/state';
  import Icono from '#lib/componentes/Icono.svelte';
</script>

<section>
  <h1>{page.status === 404 ? di('comun.esaPaginaExiste') : di('comun.algoRompio')}</h1>
  <hr class="horizonte" />
  <p class="tenue">{page.status === 404 ? di('comun.direccionLlevaNingunaSeccion') : di('comun.interfazFalloAbrirEsta')}</p>
  <a class="boton principal" href="/"><Icono n="casa" t={18} /> {di('comun.irCasa')}</a>
</section>

<style>
  section { display: grid; gap: 1.4rem; justify-items: start; padding: 16vh 0 0; max-width: 36rem; }
  hr { width: 100%; }
</style>
