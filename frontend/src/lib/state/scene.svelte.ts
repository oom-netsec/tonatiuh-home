/** La escena abierta en esta pantalla: su tema y las cámaras que enciende. Vale mientras está abierta; no toca la cuenta ni manda nada. */
class Scene {
  theme = $state<'gold' | 'ivory' | null>(null);
  cameras = $state.raw<ReadonlySet<string>>(new Set());
  set(e: { theme: 'gold' | 'ivory' | null; cameras: string[] }) { this.theme = e.theme; this.cameras = new Set(e.cameras); }
  remove() { this.theme = null; this.cameras = new Set(); }
}
export const scene = new Scene();
