<script lang="ts">
  import { di } from '#lib/idioma/idioma.svelte';
  import { api, pedir, type E } from '#lib/api/cliente';
  import { usar } from '#lib/estado/recurso.svelte';
  let { rol = $bindable() }: { rol: E['RolRed'] } = $props();
  const aps = usar('aps', () => pedir(api.GET('/red/wifi/aps')), 'wifi');
  const id = $props.id();
  // backend/internal/inventario/tipos.go (el contrato no las enlista)
  const REGLAS = [['en_linea', di('equipos.lineaContesta')], ['internet', di('equipos.salidaInternet')], ['switch', di('equipos.switch')], ['camaras', di('equipos.susCamaras')], ['computadora', di('equipos.computadoraReporta')], ['impresora', di('equipos.impresoraTinta')], ['fijo', di('equipos.siempreBien')]] as const;
</script>

<label class="etiqueta">{di('equipos.nombreControladorWiFi')} <input class="campo" list="aps-{id}" value={rol.ap ?? ''} oninput={(e) => (rol.ap = e.currentTarget.value.trim() || null)} placeholder={di('equipos.soloPuntoAcceso')} /></label>
<datalist id="aps-{id}">{#each aps.datos ?? [] as a (a.nombre)}<option value={a.nombre}></option>{/each}</datalist>
<label class="etiqueta">{di('equipos.reglaEstado')} <select class="campo" value={rol.regla ?? ''} onchange={(e) => (rol.regla = e.currentTarget.value || null)}><option value="">{di('equipos.vigilancia')}</option>{#each REGLAS as [k, t] (k)}<option value={k}>{t}</option>{/each}</select></label>
