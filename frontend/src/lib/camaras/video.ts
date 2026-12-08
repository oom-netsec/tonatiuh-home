// Cliente mínimo de go2rtc: WebRTC primero, MSE si no se puede. Señalización por WebSocket del mismo origen; sin recodificar.
// Si el video se corta después de estar en vivo, se avisa y se vuelve a intentar solo, con espera creciente y permiso nuevo cada vez.
import { di } from '#lib/idioma/idioma.svelte';
import { api, Falla, pedir } from '#lib/api/cliente';

export type Estado = 'conectando' | 'vivo' | 'cortado' | 'sin_video';
const ARRANCA = 9000; // lo que se espera la primera imagen
const MIRA = 4000; // cada cuánto se comprueba que la imagen avanza
const ESPERA_MAX = 30_000;
const ws = (ruta: string) => Object.assign(new WebSocket(new URL(ruta, location.href.replace(/^http/, 'ws'))), { binaryType: 'arraybuffer' as const });

/** Deja el video puesto en `v`. Devuelve cómo soltarlo. `al` recibe el estado y, si lo hay, lo que dijo el servidor. */
export function ver(camara: string, v: HTMLVideoElement, al: (e: Estado, mensaje?: string) => void): () => void {
  let cerrado = false, fallos = 0, hubo = false;
  let oyentes = new AbortController(); // lo que se le colgó a `v` en este intento
  let limpia: () => void = () => {};
  let despierta: () => void = () => {};
  const suelta = () => { oyentes.abort(); oyentes = new AbortController(); limpia(); limpia = () => {}; v.srcObject = null; v.removeAttribute('src'); v.load(); }; // sin load() el navegador no suelta lo que tenía cargado

  /** Promesa que se rompe cuando la conexión deja de servir; sirve antes y después de estar en vivo. */
  function rompible() {
    let romper: (m: string) => void = () => {};
    const roto = new Promise<never>((_, mal) => { romper = (m) => mal(new Error(m)); });
    roto.catch(() => {}); // puede romperse cuando ya nadie la espera
    return { roto, romper };
  }
  const juega = () => new Promise<void>((bien, mal) => { const t = setTimeout(() => mal(new Error('tarde')), ARRANCA); v.addEventListener('playing', () => { clearTimeout(t); bien(); }, { once: true, signal: oyentes.signal }); });
  /** Ya en vivo: dos miradas seguidas sin que avance el tiempo es un cuadro congelado. */
  function congelada(romper: (m: string) => void) {
    let antes = -1, quieta = 0;
    const t = setInterval(() => { const x = v.currentTime; quieta = x === antes ? quieta + 1 : 0; antes = x; if (quieta >= 2) romper('congelada'); }, MIRA);
    return () => clearInterval(t);
  }

  async function webrtc(url: string): Promise<{ roto: Promise<never> }> {
    const { roto, romper } = rompible();
    const pc = new RTCPeerConnection({ bundlePolicy: 'max-bundle' }), s = ws(url); // LAN: sin servidores STUN de fuera
    limpia = () => { s.onclose = s.onerror = null; pc.onconnectionstatechange = null; s.close(); pc.close(); };
    pc.addTransceiver('video', { direction: 'recvonly' });
    pc.addTransceiver('audio', { direction: 'recvonly' });
    const flujo = new MediaStream();
    pc.ontrack = (e) => { flujo.addTrack(e.track); e.track.onended = () => romper('fin'); v.srcObject = flujo; void v.play().catch(() => {}); };
    pc.onicecandidate = (e) => { if (e.candidate && s.readyState === 1) s.send(JSON.stringify({ type: 'webrtc/candidate', value: e.candidate.candidate })); };
    pc.onconnectionstatechange = () => { if (['failed', 'disconnected', 'closed'].includes(pc.connectionState)) romper(pc.connectionState); };
    // Aunque WebRTC podría seguir sin él, la puerta cierra el socket para que se vuelva a pedir permiso.
    s.onerror = s.onclose = () => romper('ws');
    s.onmessage = (e) => {
      if (typeof e.data !== 'string') return;
      let m: { type: string; value: string };
      try { m = JSON.parse(e.data); } catch { return romper('mensaje'); } // audit: a bad message ends this try, it doesn't throw
      if (m.type === 'webrtc/answer') void pc.setRemoteDescription({ type: 'answer', sdp: m.value }).catch(() => romper('sdp'));
      else if (m.type === 'webrtc/candidate') void pc.addIceCandidate({ candidate: m.value, sdpMid: '0' }).catch(() => {});
      else if (m.type === 'error') romper(m.value);
    };
    await Promise.race([new Promise((ok) => (s.onopen = ok)), roto]);
    await pc.setLocalDescription(await pc.createOffer());
    s.send(JSON.stringify({ type: 'webrtc/offer', value: pc.localDescription!.sdp }));
    await Promise.race([juega(), roto]);
    const para = congelada(romper), antes = limpia;
    limpia = () => { para(); antes(); };
    return { roto };
  }

  async function mse(url: string): Promise<{ roto: Promise<never> }> {
    const { roto, romper } = rompible();
    const MS = (globalThis as { ManagedMediaSource?: typeof MediaSource }).ManagedMediaSource ?? globalThis.MediaSource;
    if (!MS) throw new Error(di('camaras.sinMse'));
    const s = ws(url), m = new MS(), dir = URL.createObjectURL(m);
    limpia = () => { s.onclose = s.onerror = null; s.close(); URL.revokeObjectURL(dir); };
    s.onerror = s.onclose = () => romper('ws');
    v.disableRemotePlayback = true; // lo pide ManagedMediaSource en iPad
    v.src = dir;
    v.addEventListener('error', () => romper('medio'), { once: true, signal: oyentes.signal });
    await Promise.race([Promise.all([new Promise((ok) => (s.onopen = ok)), new Promise((ok) => m.addEventListener('sourceopen', ok, { once: true }))]), roto]);
    const CODECS = ['avc1.640029', 'avc1.64002A', 'avc1.640033', 'hvc1.1.6.L153.B0', 'mp4a.40.2', 'mp4a.40.5', 'opus'];
    let sb: SourceBuffer | null = null;
    const cola: ArrayBuffer[] = [];
    const mete = () => {
      if (!sb || sb.updating) return;
      try {
        const b = sb.buffered;
        if (b.length && b.end(b.length - 1) - b.start(0) > 20) return sb.remove(b.start(0), b.end(b.length - 1) - 8);
        const x = cola.shift();
        if (x) sb.appendBuffer(x);
        if (b.length && b.end(b.length - 1) - v.currentTime > 3) v.currentTime = b.end(b.length - 1) - 0.3; // no se atrasa
      } catch { romper('memoria'); }
    };
    s.onmessage = (e) => {
      if (typeof e.data === 'string') {
        let d: { type: string; value: string };
        try { d = JSON.parse(e.data); } catch { return romper('mensaje'); }
        if (d.type === 'error') romper(d.value);
        if (d.type === 'mse') try { sb = m.addSourceBuffer(d.value); sb.mode = 'segments'; sb.addEventListener('updateend', mete); } catch { romper('codec'); }
        return;
      }
      cola.push(e.data as ArrayBuffer);
      if (cola.length > 120) cola.splice(0, 60);
      mete();
    };
    const toca = juega(); // antes de pedir: la primera imagen puede llegar enseguida
    toca.catch(() => {});
    s.send(JSON.stringify({ type: 'mse', value: CODECS.filter((c) => MS.isTypeSupported(`video/mp4; codecs="${c}"`)).join() }));
    void v.play().catch(() => {});
    await Promise.race([toca, roto]);
    const para = congelada(romper), antes = limpia;
    limpia = () => { para(); antes(); };
    return { roto };
  }

  void (async () => {
    al('conectando');
    while (!cerrado) {
      let mensaje: string | undefined, vivo = false;
      for (const como of [webrtc, mse] as const) {
        try {
          const f = await pedir(api.GET('/camaras/{camara}/flujo', { params: { path: { camara } } })); // permiso corto: uno por intento
          if (cerrado) return;
          const { roto } = await como(como === webrtc ? f.webrtc : f.mse);
          if (cerrado) return;
          hubo = vivo = true;
          fallos = 0;
          al('vivo');
          await roto;
        } catch (f) {
          suelta();
          if (cerrado) return;
          if (f instanceof Falla && f.estado === 401) return; // ya no hay sesión: se va a entrar
          if (f instanceof Falla && (f.estado === 403 || f.estado === 404)) { al('sin_video', f.message); return; } // audit: not allowed or gone, retrying won't change it
          if (f instanceof Falla) { mensaje = f.message; break; } // no hay permiso: el otro camino tampoco servirá
          if (vivo) break; // se cortó en vivo: se espera y se empieza de nuevo
        }
      }
      al(hubo ? 'cortado' : 'sin_video', mensaje);
      const espera = Math.min(ESPERA_MAX, 1000 * 2 ** fallos++);
      await new Promise<void>((ok) => { const t = setTimeout(ok, espera); despierta = () => { clearTimeout(t); ok(); }; });
    }
  })();
  return () => { cerrado = true; suelta(); despierta(); };
}
