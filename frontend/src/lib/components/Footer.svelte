<script lang="ts" generics="T">
  import { tr } from '#lib/language/language.svelte';
  import type { Pages } from '#lib/state/pages.svelte';
  let { p, empty }: { p: Pages<T>; empty: string } = $props();
</script>

{#if p.error}<p class="warning-t" role="alert">{p.error}. <button class="link" onclick={p.ready ? p.more : p.begin}>{tr('common.retry')}</button></p>
{:else if p.ready && !p.data.length}<p class="empty">{empty}</p>
{:else if !p.ready}<p class="empty">{tr('common.loading2')}</p>
{:else if p.next}<button class="button" disabled={p.loading} onclick={p.more}>{p.loading ? tr('common.loading2') : tr('common.loadMore')}</button>{/if}

<style>.button { margin-top: 1.4rem; }</style>
