<script lang="ts">
  // On switching switch (?switch=) each screen is rebuilt with its own data: its reads are per switch.
  import type { Snippet } from 'svelte';
  import { page } from '$app/state';
  import { chosen } from '#lib/network/switches';
  let { children }: { children: Snippet } = $props();
</script>

{#key chosen(page.url)}{@render children()}{/key}
