// The house in WebGL, with the same composition as the isometric one. Draws on demand: if nothing moves, no frames.
import {
  AmbientLight, BoxGeometry, BufferGeometry, Color, DirectionalLight, ExtrudeGeometry, Group, InstancedMesh, Matrix4, Mesh, MeshBasicMaterial, MeshStandardMaterial,
  OrthographicCamera, PCFShadowMap, PMREMGenerator, PlaneGeometry, PointLight, Scene, Shape, Vector3, WebGLRenderer, Quaternion, AdditiveBlending, CanvasTexture,
} from 'three';
import { RoomEnvironment } from 'three/addons/environments/RoomEnvironment.js';
import { BOX, home, SEP, type Site } from './iso';

const K = 1.2247448714; // exact isometric: how much the iso.ts plane enlarges relative to the world
/** The canvas is wider than its box so a zoomed-in floor is not cut at the edge. */
const EDGE = 0.28;
export interface Path { a: Site; b: Site; cable: boolean; enters: number; exits: number }
export interface Colors { light: string; metal: string; deep: string }

/** Is there hardware WebGL2? In software it is slow: better to stay on Plus. */
export function webglWorks(r: WebGLRenderer): boolean {
  const gl = r.getContext(), x = gl.getExtension('WEBGL_debug_renderer_info');
  const n = x ? String(gl.getParameter(x.UNMASKED_RENDERER_WEBGL)) : '';
  return !/swiftshader|llvmpipe|software|softpipe/i.test(n);
}

export function create(canvas: HTMLCanvasElement, al: { frame: (projects: (s: Site, z?: number) => [number, number]) => void; animating: (ms: number) => void; lost: () => void }) {
  const r = new WebGLRenderer({ canvas: canvas, antialias: true, alpha: true, powerPreference: 'low-power' });
  r.setPixelRatio(Math.min(2, devicePixelRatio));
  r.shadowMap.enabled = true;
  r.shadowMap.type = PCFShadowMap;
  const scene = new Scene();
  const pm = new PMREMGenerator(r), room = new RoomEnvironment();
  scene.environment = pm.fromScene(room, 0.04).texture;
  scene.environmentIntensity = 0.5;
  pm.dispose();

  const gold = new MeshStandardMaterial({ metalness: 1, roughness: 0.3, envMapIntensity: 1.5 });
  const stone = new MeshStandardMaterial({ color: 0x141317, metalness: 0.2, roughness: 0.55, envMapIntensity: 0.12 });
  const extWallSegment = new MeshStandardMaterial({ color: 0x2c2a30, metalness: 0.2, roughness: 0.55, envMapIntensity: 0.3 });
  const intWallSegment = new MeshStandardMaterial({ color: 0x222025, metalness: 0.15, roughness: 0.65, envMapIntensity: 0.25 });
  const luzMat = new MeshBasicMaterial({ transparent: true, blending: AdditiveBlending, depthWrite: false, depthTest: false });
  const floors = new Map<string, Group>();
  const shadow = <T extends Mesh | InstancedMesh>(m: T) => { m.castShadow = m.receiveShadow = true; return m; };

  home.floors.forEach((p, i) => {
    const g = new Group();
    g.position.y = i * SEP;
    const f = new Shape();
    f.moveTo(0, 0); f.lineTo(home.width, 0); f.lineTo(home.width, home.depth); f.lineTo(0, home.depth);
    const slab = shadow(new Mesh(new ExtrudeGeometry(f, { depth: 16, bevelEnabled: true, bevelSize: 2, bevelThickness: 2, bevelSegments: 2 }), stone));
    slab.rotation.x = Math.PI / 2;
    g.add(slab);
    const segments: { ext: boolean; a: number[]; b: number[]; height: number; y0: number; gr: number }[] = p.wallSegments.map((m) => ({ ext: m.ext, a: m.a, b: m.b, height: m.height, y0: 0, gr: m.ext ? 12 : 8 }));
    const edges: [number[], number[], number, number][] = [...p.wallSegments.filter((m) => m.ext).map((m) => [m.a, m.b, m.height, 3.4] as [number[], number[], number, number]), [[0, home.depth], [home.width, home.depth], 1, 5], [[home.width, 0], [home.width, home.depth], 1, 5], [[0, 0], [home.width, 0], 1, 2], [[0, 0], [0, home.depth], 1, 2]];
    const cube = new BoxGeometry(1, 1, 1), M = new Matrix4(), q = new Quaternion();
    const put = (list: { a: number[]; b: number[]; height: number; y: number; gr: number }[], mat: MeshStandardMaterial) => {
      const im = shadow(new InstancedMesh(cube, mat, list.length));
      list.forEach((t, k) => {
        const [x0, z0, x1, z1] = [t.a[0]!, t.a[1]!, t.b[0]!, t.b[1]!];
        im.setMatrixAt(k, M.compose(new Vector3((x0 + x1) / 2, t.y, (z0 + z1) / 2), q, new Vector3(Math.max(t.gr, Math.abs(x1 - x0) + t.gr), t.height, Math.max(t.gr, Math.abs(z1 - z0) + t.gr))));
      });
      im.computeBoundingSphere();
      g.add(im);
    };
    put(segments.filter((t) => t.ext).map((t) => ({ ...t, y: t.height / 2 })), extWallSegment);
    put(segments.filter((t) => !t.ext).map((t) => ({ ...t, y: t.height / 2 })), intWallSegment);
    put(edges.map(([a, b, y, gr]) => ({ a, b, height: gr, y: y + 1, gr })), gold);
    if (p.beams.length) { // terrace pergola
      const c = p.rooms.find((x) => x.type === 'terrace');
      if (c) { const ys = c.polygon.map((v) => v[1]!), y0 = Math.min(...ys), y1 = Math.max(...ys), n = Math.round((y1 - y0) / 88); put(Array.from({ length: n + 1 }, (_, k) => { const z = y0 + ((y1 - y0) * k) / n; return { a: [0, z], b: [home.width, z], height: 4, y: 95, gr: 4 }; }).concat([{ a: [0, y0], b: [0, y1], height: 4, y: 95, gr: 4 }, { a: [home.width, y0], b: [home.width, y1], height: 4, y: 95, gr: 4 }]), gold); }
    }
    floors.set(p.id, g);
    scene.add(g);
  });

  scene.add(new AmbientLight(0xfff1d6, 0.1));
  // One warm light per floor: gives light falloff, which sunlight alone would not give in an orthographic view.
  home.floors.forEach((_, i) => { const l = new PointLight(0xffdf9e, 260000, 1500, 1.75); l.position.set(330, i * SEP + 210, 360); scene.add(l); });
  const sun = new DirectionalLight(0xffe2a8, 1.15);
  sun.position.set(-500, 2300, 1500);
  sun.target.position.set(228, 500, 800);
  sun.castShadow = true;
  sun.shadow.mapSize.set(2048, 2048);
  Object.assign(sun.shadow.camera, { left: -1500, right: 1500, top: 1700, bottom: -1500, near: 200, far: 4500 });
  sun.shadow.bias = -0.0008;
  sun.shadow.normalBias = 3;
  scene.add(sun, sun.target);
  const against = new DirectionalLight(0xbfd0ff, 0.5);
  against.position.set(1800, 900, -900);
  scene.add(against);
  r.shadowMap.autoUpdate = false;
  r.shadowMap.needsUpdate = true;

  // Travelling lights: a single InstancedMesh
  const TOTAL = 90;
  const cv = document.createElement('canvas');
  cv.width = cv.height = 64;
  const c2 = cv.getContext('2d')!, gr = c2.createRadialGradient(32, 32, 0, 32, 32, 32);
  gr.addColorStop(0, '#fff'); gr.addColorStop(0.2, 'rgba(255,255,255,.75)'); gr.addColorStop(1, 'rgba(255,255,255,0)');
  c2.fillStyle = gr; c2.fillRect(0, 0, 64, 64);
  luzMat.map = new CanvasTexture(cv);
  const lights = new InstancedMesh(new PlaneGeometry(44, 44), luzMat, TOTAL);
  lights.frustumCulled = false;
  lights.renderOrder = 5;
  lights.count = 0;
  scene.add(lights);

  const cam = new OrthographicCamera(-1, 1, 1, -1, 10, 9000);
  const CENTER = new Vector3(home.width / 2, 0.5 * (home.width / 2 + home.depth / 2) - (BOX.y + BOX.height / 2), home.depth / 2);
  let az = 0, el = 0, azM = 0, m = 0; // rotation relative to the isometric view
  let zoom = 1, zoomM = 1;
  const focus = CENTER.clone(), mFocus = CENTER.clone();
  let an = 1, alt = 1, scale = 1, box = 1;

  let flights: { p: Vector3[]; t0: number; lasts: number; length: number[] }[] = [];
  let frame = 0, dirty = true, previous = 0;

  function camera() {
    const a = Math.PI / 4 + az, e = Math.atan(1 / Math.SQRT2) + el, R = 4000;
    cam.position.set(focus.x + R * Math.cos(e) * Math.sin(a), focus.y + R * Math.sin(e), focus.z + R * Math.cos(e) * Math.cos(a));
    cam.lookAt(focus);
    const w = an / scale / K / 2 / zoom, h = alt / scale / K / 2 / zoom;
    Object.assign(cam, { left: -w, right: w, top: h, bottom: -h });
    cam.updateProjectionMatrix();
    cam.updateMatrixWorld();
  }
  const v = new Vector3(), m4 = new Matrix4(), one = new Vector3();
  const heightOf = (s: Site, z: number) => Math.max(0, home.floors.findIndex((p) => p.id === s.floor)) * SEP + z;
  const point = (s: Site, z = 46) => new Vector3(s.x, heightOf(s, z), s.y);
  const projects = (s: Site, z = 46): [number, number] => { v.set(s.x, heightOf(s, z), s.y).project(cam); return [((v.x + 1) / 2) * an - box * EDGE, ((1 - v.y) / 2) * alt]; };

  function paints(t: number) {
    frame = 0;
    if (document.hidden) return;
    const dt = previous ? Math.min(64, t - previous) : 16;
    const about = 1 - Math.exp(-dt / 170);
    const moves = Math.abs(azM - az) + Math.abs(m - el) > 1e-4 || Math.abs(zoomM - zoom) > 1e-3 || focus.distanceToSquared(mFocus) > 0.2;
    if (!moves && flights.length && !dirty && t - previous < 30) { frame = requestAnimationFrame(paints); return; } // lights only: 30 fps
    previous = t;
    if (moves) { az += (azM - az) * about; el += (m - el) * about; zoom += (zoomM - zoom) * about; focus.lerp(mFocus, about); }
    else { az = azM; el = m; zoom = zoomM; focus.copy(mFocus); }
    camera();
    let n = 0;
    flights = flights.filter((x) => t < x.t0 + x.lasts);
    for (const x of flights) {
      const f = (t - x.t0) / x.lasts;
      if (f < 0 || n >= TOTAL) continue;
      const d = f * x.length[x.length.length - 1]!;
      let k = 1;
      while (k < x.length.length - 1 && x.length[k]! < d) k++;
      v.lerpVectors(x.p[k - 1]!, x.p[k]!, (d - x.length[k - 1]!) / Math.max(1e-6, x.length[k]! - x.length[k - 1]!));
      const s = Math.min(1, Math.min(f, 1 - f) * 7) / Math.sqrt(zoom);
      lights.setMatrixAt(n++, m4.compose(v, cam.quaternion, one.setScalar(s)));
    }
    lights.count = n;
    lights.instanceMatrix.needsUpdate = true;
    r.render(scene, cam);
    al.frame(projects);
    dirty = false;
    if (moves || flights.length) frame = requestAnimationFrame(paints);
    else previous = 0;
  }
  const asks = () => { dirty = true; if (!frame) frame = requestAnimationFrame(paints); };
  const wakes = () => { if (!document.hidden) asks(); };
  document.addEventListener('visibilitychange', wakes);
  const lost = (e: Event) => { e.preventDefault(); al.lost(); };
  canvas.addEventListener('webglcontextlost', lost);
  // The page leaving copies this canvas (motion/choreography.ts leave): its drawing is only readable in the task that rendered it.
  canvas.addEventListener('repaint', () => r.render(scene, cam));

  return {
    render: r,
    size(w: number, h: number) { box = w; an = w * (1 + 2 * EDGE); alt = h; scale = Math.min(w / BOX.width, h / BOX.height); r.setSize(an, h, false); asks(); },
    colors(c: Colors) { gold.color = new Color(c.metal); gold.emissive = new Color(c.deep); gold.emissiveIntensity = 0.34; luzMat.color = new Color(c.light); sun.color = new Color(c.light); asks(); },
    rotate(dx: number, dy: number) { azM = Math.max(-0.6, Math.min(0.6, azM - dx * 0.004)); m = Math.max(-0.25, Math.min(0.42, m + dy * 0.003)); al.animating(500); asks(); },
    center() { azM = m = 0; asks(); },
    fly(floor: string | null) {
      floors.forEach((g, id) => { g.visible = !floor || id === floor; });
      r.shadowMap.needsUpdate = true;
      zoomM = floor ? 1.62 : 1;
      if (floor) mFocus.set(home.width / 2, home.floors.findIndex((p) => p.id === floor) * SEP, home.depth / 2); else mFocus.copy(CENTER);
      azM = m = 0;
      al.animating(900);
      asks();
    },
    wave(routes: Path[]) {
      if (document.hidden || flights.length) return;
      const order = [...routes].sort((a, b) => b.enters + b.exits - a.enters - a.exits), t = performance.now();
      const N = Math.min(TOTAL, order.length * 3);
      for (let i = 0; i < N; i++) {
        const x = order[i % order.length]!, round = Math.floor(i / order.length), low = (round % 2 === 0) === x.enters >= x.exits;
        const p = x.cable ? [point(x.a), point(x.a, 4), point({ ...x.a, x: x.b.x }, 4), point({ ...x.b, floor: x.a.floor }, 4), ...(x.a.floor !== x.b.floor ? [point(x.b, 4)] : []), point(x.b)] : [point(x.a), point(x.b)];
        if (low) p.reverse();
        const length = [0];
        for (let k = 1; k < p.length; k++) length.push(length[k - 1]! + p[k]!.distanceTo(p[k - 1]!));
        flights.push({ p, length, t0: t + (i % order.length) * 45 + round * 560, lasts: Math.max(900, Math.min(3400, length[length.length - 1]! * 2.6)) });
      }
      al.animating(3000);
      asks();
    },
    release() {
      cancelAnimationFrame(frame);
      document.removeEventListener('visibilitychange', wakes);
      canvas.removeEventListener('webglcontextlost', lost);
      scene.traverse((or) => { if (or instanceof Mesh) (or.geometry as BufferGeometry).dispose(); });
      for (const m of [gold, stone, extWallSegment, intWallSegment, luzMat]) m.dispose();
      luzMat.map?.dispose();
      scene.environment?.dispose();
      room.dispose();
      r.dispose();
    },
  };
}
