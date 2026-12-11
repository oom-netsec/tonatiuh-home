<script lang="ts" generics="T">
  // One place for loading, error and empty. If there was data already, an error does not clear it: a notice goes on top.
  import { tr } from '#lib/language/language.svelte';
  import type { ComponentProps, Snippet } from 'svelte';
  import type { Resource } from '#lib/state/resource.svelte';
  import Skeleton from './Skeleton.svelte';
  import Icon from './Icon.svelte';
  let { r, children, empty, isEmpty = (d: T) => Array.isArray(d) && d.length === 0, rows = 4, shape }: { r: Resource<T>; children: Snippet<[T]>; empty?: string; isEmpty?: (d: T) => boolean; rows?: number; shape?: ComponentProps<typeof Skeleton>['shape'] } = $props();
</script>

{#if r.data !== null}
  {#if r.error}<p class="error-note" role="status"><Icon n="warning" t={16} /> {tr('common.showingLastReading', { error: r.error.message })} <button class="link" onclick={r.load}>{tr('common.retry')}</button></p>{/if}
  {#if empty && isEmpty(r.data)}<p class="empty">{empty}</p>{:else}{@render children(r.data)}{/if}
{:else if r.error?.state === 404}
  <p class="empty" role="status">{r.error.message}.</p>
{:else if r.error}
  {@const calm = r.error.state === 503}
  <div class="error" role={calm ? 'status' : 'alert'}>
    <Icon n={calm ? 'clock' : r.error.code === 'no_network' ? 'unknown' : 'warning'} t={28} />
    <p>{r.error.message}</p>
    {#if r.error.requestId && !calm}<p class="id">{tr('common.request', { v1: r.error.requestId.slice(0, 8) })}</p>{/if}
    <button class="button" onclick={r.load}>{tr('common.retry')}</button>
  </div>
{:else}
  <Skeleton {shape} {rows} />
{/if}

<style>
  .error { display: grid; justify-items: start; gap: 0.75rem; padding: 2rem 0; color: var(--t2); }
  .error p { margin: 0; color: var(--t1); }
  .error .id { font: 400 0.78rem var(--mono); color: var(--t3); }
  .error-note { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem; margin: 0 0 1rem; color: var(--warning); font-size: 0.875rem; }
</style>
