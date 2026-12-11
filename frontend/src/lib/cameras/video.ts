// Minimal go2rtc client: WebRTC first, MSE if that fails. Signalling over a same-origin WebSocket; no transcoding.
// If the video drops after being live, it says so and retries on its own, with growing waits and a fresh permission each time.
import { tr } from '#lib/language/language.svelte';
import { api, Failure, request } from '#lib/api/client';

export type State = 'connecting' | 'live' | 'cut' | 'no_video';
const STARTS = 9000; // how long to wait for the first picture
const LOOKS = 4000; // how often to check that the picture is moving
const MAX_WAIT = 30_000;
const ws = (path: string) => Object.assign(new WebSocket(new URL(path, location.href.replace(/^http/, 'ws'))), { binaryType: 'arraybuffer' as const });

/** Puts the video in `v`. Returns how to release it. `al` gets the state and, if any, what the server said. */
export function view(camera: string, v: HTMLVideoElement, al: (e: State, message?: string) => void): () => void {
  let closed = false, failures = 0, was = false;
  let listeners = new AbortController(); // what was attached to `v` in this attempt
  let clean: () => void = () => {};
  let wakes: () => void = () => {};
  const loose = () => { listeners.abort(); listeners = new AbortController(); clean(); clean = () => {}; v.srcObject = null; v.removeAttribute('src'); v.load(); }; // without load() the browser keeps what it had loaded

  /** A promise that rejects when the connection stops working; works before and after going live. */
  function breakable() {
    let split: (m: string) => void = () => {};
    const broken = new Promise<never>((_, badStreams) => { split = (m) => badStreams(new Error(m)); });
    broken.catch(() => {}); // it can reject when nobody awaits it any more
    return { broken, split };
  }
  const plays = () => new Promise<void>((ok, badStreams) => { const t = setTimeout(() => badStreams(new Error('late')), STARTS); v.addEventListener('playing', () => { clearTimeout(t); ok(); }, { once: true, signal: listeners.signal }); });
  /** Once live: two checks in a row with no time advance is a frozen frame. */
  function frozen(split: (m: string) => void) {
    let before = -1, still = 0;
    const t = setInterval(() => { const x = v.currentTime; still = x === before ? still + 1 : 0; before = x; if (still >= 2) split('frozen'); }, LOOKS);
    return () => clearInterval(t);
  }

  async function webrtc(url: string): Promise<{ broken: Promise<never> }> {
    const { broken, split } = breakable();
    const pc = new RTCPeerConnection({ bundlePolicy: 'max-bundle' }), s = ws(url); // LAN: no outside STUN servers
    clean = () => { s.onclose = s.onerror = null; pc.onconnectionstatechange = null; s.close(); pc.close(); };
    pc.addTransceiver('video', { direction: 'recvonly' });
    pc.addTransceiver('audio', { direction: 'recvonly' });
    const stream = new MediaStream();
    pc.ontrack = (e) => { stream.addTrack(e.track); e.track.onended = () => split('end'); v.srcObject = stream; void v.play().catch(() => {}); };
    pc.onicecandidate = (e) => { if (e.candidate && s.readyState === 1) s.send(JSON.stringify({ type: 'webrtc/candidate', value: e.candidate.candidate })); };
    pc.onconnectionstatechange = () => { if (['failed', 'disconnected', 'closed'].includes(pc.connectionState)) split(pc.connectionState); };
    // Though WebRTC could go on without it, the gate closes the socket so permission is asked again.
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
    v.disableRemotePlayback = true; // ManagedMediaSource requires it on iPad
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
        if (b.length && b.end(b.length - 1) - v.currentTime > 3) v.currentTime = b.end(b.length - 1) - 0.3; // doesn't fall behind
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
    const touches = plays(); // before asking: the first picture can arrive right away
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
          const f = await request(api.GET('/cameras/{camera}/stream', { params: { path: { camera } } })); // short-lived permission: one per attempt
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
          if (f instanceof Failure && f.state === 401) return; // no session any more: heading to sign-in
          if (f instanceof Failure && (f.state === 403 || f.state === 404)) { al('no_video', f.message); return; } // audit: not allowed or gone, retrying won't change it
          if (f instanceof Failure) { message = f.message; break; } // no permission: the other path won't work either
          if (live) break; // dropped while live: wait and start over
        }
      }
      al(was ? 'cut' : 'no_video', message);
      const wait = Math.min(MAX_WAIT, 1000 * 2 ** failures++);
      await new Promise<void>((ok) => { const t = setTimeout(ok, wait); wakes = () => { clearTimeout(t); ok(); }; });
    }
  })();
  return () => { closed = true; loose(); wakes(); };
}
