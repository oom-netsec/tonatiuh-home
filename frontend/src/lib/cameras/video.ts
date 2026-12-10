// Cliente mínimo de go2rtc: WebRTC primero, MSE si no se puede. Señalización por WebSocket del mismo origen; sin recodificar.
// Si el video se corta después de estar en vivo, se avisa y se vuelve a intentar solo, con espera creciente y permiso nuevo cada vez.
import { tr } from '#lib/language/language.svelte';
import { api, Failure, request } from '#lib/api/client';

export type State = 'connecting' | 'live' | 'cut' | 'no_video';
const STARTS = 9000; // lo que se espera la primera imagen
const LOOKS = 4000; // cada cuánto se comprueba que la imagen avanza
const MAX_WAIT = 30_000;
const ws = (path: string) => Object.assign(new WebSocket(new URL(path, location.href.replace(/^http/, 'ws'))), { binaryType: 'arraybuffer' as const });

/** Deja el video puesto en `v`. Devuelve cómo soltarlo. `al` recibe el estado y, si lo hay, lo que dijo el servidor. */
export function view(camera: string, v: HTMLVideoElement, al: (e: State, message?: string) => void): () => void {
  let closed = false, failures = 0, was = false;
  let listeners = new AbortController(); // lo que se le colgó a `v` en este intento
  let clean: () => void = () => {};
  let wakes: () => void = () => {};
  const loose = () => { listeners.abort(); listeners = new AbortController(); clean(); clean = () => {}; v.srcObject = null; v.removeAttribute('src'); v.load(); }; // sin load() el navegador no suelta lo que tenía cargado

  /** Promesa que se rompe cuando la conexión deja de servir; sirve antes y después de estar en vivo. */
  function breakable() {
    let split: (m: string) => void = () => {};
    const broken = new Promise<never>((_, badStreams) => { split = (m) => badStreams(new Error(m)); });
    broken.catch(() => {}); // puede romperse cuando ya nadie la espera
    return { broken, split };
  }
  const plays = () => new Promise<void>((ok, badStreams) => { const t = setTimeout(() => badStreams(new Error('late')), STARTS); v.addEventListener('playing', () => { clearTimeout(t); ok(); }, { once: true, signal: listeners.signal }); });
  /** Ya en vivo: dos miradas seguidas sin que avance el tiempo es un cuadro congelado. */
  function frozen(split: (m: string) => void) {
    let before = -1, still = 0;
    const t = setInterval(() => { const x = v.currentTime; still = x === before ? still + 1 : 0; before = x; if (still >= 2) split('frozen'); }, LOOKS);
    return () => clearInterval(t);
  }

  async function webrtc(url: string): Promise<{ broken: Promise<never> }> {
    const { broken, split } = breakable();
    const pc = new RTCPeerConnection({ bundlePolicy: 'max-bundle' }), s = ws(url); // LAN: sin servidores STUN de fuera
    clean = () => { s.onclose = s.onerror = null; pc.onconnectionstatechange = null; s.close(); pc.close(); };
    pc.addTransceiver('video', { direction: 'recvonly' });
    pc.addTransceiver('audio', { direction: 'recvonly' });
    const stream = new MediaStream();
    pc.ontrack = (e) => { stream.addTrack(e.track); e.track.onended = () => split('end'); v.srcObject = stream; void v.play().catch(() => {}); };
    pc.onicecandidate = (e) => { if (e.candidate && s.readyState === 1) s.send(JSON.stringify({ type: 'webrtc/candidate', value: e.candidate.candidate })); };
    pc.onconnectionstatechange = () => { if (['failed', 'disconnected', 'closed'].includes(pc.connectionState)) split(pc.connectionState); };
    // Aunque WebRTC podría seguir sin él, la puerta cierra el socket para que se vuelva a pedir permiso.
    s.onerror = s.onclose = () => split('ws');
    s.onmessage = (e) => {
      if (typeof e.data !== 'string') return;
      let m: { type: string; value: string };
      try { m = JSON.parse(e.data); } catch { return split('message'); } // audit: a bad message ends this try, it doesn't throw
      if (m.type === 'webrtc/answer') void pc.setRemoteDescription({ type: 'answer', sdp: m.value }).catch(() => split('sdp'));
      else if (m.type === 'webrtc/candidate') void pc.addIceCandidate({ candidate: m.value, sdpMid: '0' }).catch(() => {});
      else if (m.type === 'error') split(m.value);
    };
    await Promise.race([new Promise((ok) => (s.onopen = ok)), broken]);
    await pc.setLocalDescription(await pc.createOffer());
    s.send(JSON.stringify({ type: 'webrtc/offer', value: pc.localDescription!.sdp }));
    await Promise.race([plays(), broken]);
    const para = frozen(split), before = clean;
    clean = () => { para(); before(); };
    return { broken };
  }

  async function mse(url: string): Promise<{ broken: Promise<never> }> {
    const { broken, split } = breakable();
    const MS = (globalThis as { ManagedMediaSource?: typeof MediaSource }).ManagedMediaSource ?? globalThis.MediaSource;
    if (!MS) throw new Error(tr('cameras.noMse'));
    const s = ws(url), m = new MS(), dir = URL.createObjectURL(m);
    clean = () => { s.onclose = s.onerror = null; s.close(); URL.revokeObjectURL(dir); };
    s.onerror = s.onclose = () => split('ws');
    v.disableRemotePlayback = true; // lo pide ManagedMediaSource en iPad
    v.src = dir;
    v.addEventListener('error', () => split('middle'), { once: true, signal: listeners.signal });
    await Promise.race([Promise.all([new Promise((ok) => (s.onopen = ok)), new Promise((ok) => m.addEventListener('sourceopen', ok, { once: true }))]), broken]);
    const CODECS = ['avc1.640029', 'avc1.64002A', 'avc1.640033', 'hvc1.1.6.L153.B0', 'mp4a.40.2', 'mp4a.40.5', 'opus'];
    let sb: SourceBuffer | null = null;
    const queue: ArrayBuffer[] = [];
    const puts = () => {
      if (!sb || sb.updating) return;
      try {
        const b = sb.buffered;
        if (b.length && b.end(b.length - 1) - b.start(0) > 20) return sb.remove(b.start(0), b.end(b.length - 1) - 8);
        const x = queue.shift();
        if (x) sb.appendBuffer(x);
        if (b.length && b.end(b.length - 1) - v.currentTime > 3) v.currentTime = b.end(b.length - 1) - 0.3; // no se atrasa
      } catch { split('memoria'); }
    };
    s.onmessage = (e) => {
      if (typeof e.data === 'string') {
        let d: { type: string; value: string };
        try { d = JSON.parse(e.data); } catch { return split('message'); }
        if (d.type === 'error') split(d.value);
        if (d.type === 'mse') try { sb = m.addSourceBuffer(d.value); sb.mode = 'segments'; sb.addEventListener('updateend', puts); } catch { split('codec'); }
        return;
      }
      queue.push(e.data as ArrayBuffer);
      if (queue.length > 120) queue.splice(0, 60);
      puts();
    };
    const touches = plays(); // antes de pedir: la primera imagen puede llegar enseguida
    touches.catch(() => {});
    s.send(JSON.stringify({ type: 'mse', value: CODECS.filter((c) => MS.isTypeSupported(`video/mp4; codecs="${c}"`)).join() }));
    void v.play().catch(() => {});
    await Promise.race([touches, broken]);
    const para = frozen(split), before = clean;
    clean = () => { para(); before(); };
    return { broken };
  }

  void (async () => {
    al('connecting');
    while (!closed) {
      let message: string | undefined, live = false;
      for (const how of [webrtc, mse] as const) {
        try {
          const f = await request(api.GET('/cameras/{camera}/stream', { params: { path: { camera } } })); // permiso corto: uno por intento
          if (closed) return;
          const { broken } = await how(how === webrtc ? f.webrtc : f.mse);
          if (closed) return;
          was = live = true;
          failures = 0;
          al('live');
          await broken;
        } catch (f) {
          loose();
          if (closed) return;
          if (f instanceof Failure && f.state === 401) return; // ya no hay sesión: se va a entrar
          if (f instanceof Failure && (f.state === 403 || f.state === 404)) { al('no_video', f.message); return; } // audit: not allowed or gone, retrying won't change it
          if (f instanceof Failure) { message = f.message; break; } // no hay permiso: el otro camino tampoco servirá
          if (live) break; // se cortó en vivo: se espera y se empieza de nuevo
        }
      }
      al(was ? 'cut' : 'no_video', message);
      const wait = Math.min(MAX_WAIT, 1000 * 2 ** failures++);
      await new Promise<void>((ok) => { const t = setTimeout(ok, wait); wakes = () => { clearTimeout(t); ok(); }; });
    }
  })();
  return () => { closed = true; loose(); wakes(); };
}
