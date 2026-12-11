import { replaceState } from '$app/navigation';

/** Keeps the filters in the URL, to share it or come back; an empty one is removed. Adds no step to «back». */
export function atAddress(filters: Record<string, string>) {
  const u = new URL(location.href);
  for (const [k, v] of Object.entries(filters)) if (v) u.searchParams.set(k, v); else u.searchParams.delete(k);
  replaceState(u, {});
}
