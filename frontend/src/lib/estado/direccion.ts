import { replaceState } from '$app/navigation';

/** Deja los filtros en la dirección, para compartirla o volver; uno vacío se quita. No agrega un paso a «atrás». */
export function enDireccion(filtros: Record<string, string>) {
  const u = new URL(location.href);
  for (const [k, v] of Object.entries(filtros)) if (v) u.searchParams.set(k, v); else u.searchParams.delete(k);
  replaceState(u, {});
}
