<script lang="ts">
  // Al cambiar de switch (?switch=) cada pantalla se vuelve a armar con lo suyo: sus lecturas son por switch.
  import type { Snippet } from 'svelte';
  import { page } from '$app/state';
  import { elegido } from '#lib/red/switches';
  let { children }: { children: Snippet } = $props();
</script>

{#key elegido(page.url)}{@render children()}{/key}
