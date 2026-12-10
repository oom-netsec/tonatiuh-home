<script lang="ts">
  import { ICONS } from './icons';
  let { n, t = 20, title }: { n: string; t?: number; title?: string } = $props();
</script>

<svg width="{t / 16}rem" height="{t / 16}rem" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="square" stroke-linejoin="miter" role={title ? 'img' : undefined} aria-label={title} aria-hidden={title ? undefined : 'true'}>
  <path d={ICONS[n] ?? ICONS.device} />
</svg>

<style>
  svg { flex: none; display: block; }
</style>
