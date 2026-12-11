/** The scene open on this screen: its theme and the cameras it turns on. Lasts while it is open; touches neither the account nor sends anything. */
class Scene {
  theme = $state<'gold' | 'ivory' | null>(null);
  cameras = $state.raw<ReadonlySet<string>>(new Set());
  set(e: { theme: 'gold' | 'ivory' | null; cameras: string[] }) { this.theme = e.theme; this.cameras = new Set(e.cameras); }
  remove() { this.theme = null; this.cameras = new Set(); }
}
export const scene = new Scene();
