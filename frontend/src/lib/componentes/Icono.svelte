<script lang="ts">
  import { ICONOS } from './iconos';
  let { n, t = 20, titulo }: { n: string; t?: number; titulo?: string } = $props();
</script>

<svg width="{t / 16}rem" height="{t / 16}rem" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="square" stroke-linejoin="miter" role={titulo ? 'img' : undefined} aria-label={titulo} aria-hidden={titulo ? undefined : 'true'}>
  <path d={ICONOS[n] ?? ICONOS.equipo} />
</svg>

<style>
  svg { flex: none; display: block; }
</style>
