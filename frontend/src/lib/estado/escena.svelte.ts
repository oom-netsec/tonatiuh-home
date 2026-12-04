/** La escena abierta en esta pantalla: su tema y las cámaras que enciende. Vale mientras está abierta; no toca la cuenta ni manda nada. */
class Escena {
  tema = $state<'oro' | 'marfil' | null>(null);
  camaras = $state.raw<ReadonlySet<string>>(new Set());
  poner(e: { tema: 'oro' | 'marfil' | null; camaras: string[] }) { this.tema = e.tema; this.camaras = new Set(e.camaras); }
  quitar() { this.tema = null; this.camaras = new Set(); }
}
export const escena = new Escena();
