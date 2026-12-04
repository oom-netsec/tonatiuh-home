// La casa en WebGL, con la misma composición que la isométrica. Dibuja bajo demanda: si nada se mueve, no hay cuadros.
import {
  AmbientLight, BoxGeometry, BufferGeometry, Color, DirectionalLight, ExtrudeGeometry, Group, InstancedMesh, Matrix4, Mesh, MeshBasicMaterial, MeshStandardMaterial,
  OrthographicCamera, PCFShadowMap, PMREMGenerator, PlaneGeometry, PointLight, Scene, Shape, Vector3, WebGLRenderer, Quaternion, AdditiveBlending, CanvasTexture,
} from 'three';
import { RoomEnvironment } from 'three/addons/environments/RoomEnvironment.js';
import { CAJA, casa, SEP, type Sitio } from './iso';

const K = 1.2247448714; // isométrica exacta: lo que el plano de iso.ts agranda respecto al mundo
/** El lienzo es más ancho que su caja para que el piso acercado no se corte en la orilla. */
const ORILLA = 0.28;
export interface Ruta { a: Sitio; b: Sitio; cable: boolean; entra: number; sale: number }
export interface Colores { luz: string; metal: string; hondo: string }

/** ¿Hay WebGL2 por hardware? Por software se ve lento: mejor quedarse en Plus. */
export function sirve(r: WebGLRenderer): boolean {
  const gl = r.getContext(), x = gl.getExtension('WEBGL_debug_renderer_info');
  const n = x ? String(gl.getParameter(x.UNMASKED_RENDERER_WEBGL)) : '';
  return !/swiftshader|llvmpipe|software|softpipe/i.test(n);
}

export function crear(lienzo: HTMLCanvasElement, al: { cuadro: (proyecta: (s: Sitio, z?: number) => [number, number]) => void; animando: (ms: number) => void; perdio: () => void }) {
  const r = new WebGLRenderer({ canvas: lienzo, antialias: true, alpha: true, powerPreference: 'low-power' });
  r.setPixelRatio(Math.min(2, devicePixelRatio));
  r.shadowMap.enabled = true;
  r.shadowMap.type = PCFShadowMap;
  const escena = new Scene();
  const pm = new PMREMGenerator(r), cuarto = new RoomEnvironment();
  escena.environment = pm.fromScene(cuarto, 0.04).texture;
  escena.environmentIntensity = 0.5;
  pm.dispose();

  const oro = new MeshStandardMaterial({ metalness: 1, roughness: 0.3, envMapIntensity: 1.5 });
  const piedra = new MeshStandardMaterial({ color: 0x141317, metalness: 0.2, roughness: 0.55, envMapIntensity: 0.12 });
  const muroExt = new MeshStandardMaterial({ color: 0x2c2a30, metalness: 0.2, roughness: 0.55, envMapIntensity: 0.3 });
  const muroInt = new MeshStandardMaterial({ color: 0x222025, metalness: 0.15, roughness: 0.65, envMapIntensity: 0.25 });
  const luzMat = new MeshBasicMaterial({ transparent: true, blending: AdditiveBlending, depthWrite: false, depthTest: false });
  const pisos = new Map<string, Group>();
  const sombra = <T extends Mesh | InstancedMesh>(m: T) => { m.castShadow = m.receiveShadow = true; return m; };

  casa.pisos.forEach((p, i) => {
    const g = new Group();
    g.position.y = i * SEP;
    const f = new Shape();
    f.moveTo(0, 0); f.lineTo(casa.ancho, 0); f.lineTo(casa.ancho, casa.fondo); f.lineTo(0, casa.fondo);
    const losa = sombra(new Mesh(new ExtrudeGeometry(f, { depth: 16, bevelEnabled: true, bevelSize: 2, bevelThickness: 2, bevelSegments: 2 }), piedra));
    losa.rotation.x = Math.PI / 2;
    g.add(losa);
    const tramos: { ext: boolean; a: number[]; b: number[]; alto: number; y0: number; gr: number }[] = p.muros.map((m) => ({ ext: m.ext, a: m.a, b: m.b, alto: m.alto, y0: 0, gr: m.ext ? 12 : 8 }));
    const filos: [number[], number[], number, number][] = [...p.muros.filter((m) => m.ext).map((m) => [m.a, m.b, m.alto, 3.4] as [number[], number[], number, number]), [[0, casa.fondo], [casa.ancho, casa.fondo], 1, 5], [[casa.ancho, 0], [casa.ancho, casa.fondo], 1, 5], [[0, 0], [casa.ancho, 0], 1, 2], [[0, 0], [0, casa.fondo], 1, 2]];
    const cubo = new BoxGeometry(1, 1, 1), M = new Matrix4(), q = new Quaternion();
    const pon = (lista: { a: number[]; b: number[]; alto: number; y: number; gr: number }[], mat: MeshStandardMaterial) => {
      const im = sombra(new InstancedMesh(cubo, mat, lista.length));
      lista.forEach((t, k) => {
        const [x0, z0, x1, z1] = [t.a[0]!, t.a[1]!, t.b[0]!, t.b[1]!];
        im.setMatrixAt(k, M.compose(new Vector3((x0 + x1) / 2, t.y, (z0 + z1) / 2), q, new Vector3(Math.max(t.gr, Math.abs(x1 - x0) + t.gr), t.alto, Math.max(t.gr, Math.abs(z1 - z0) + t.gr))));
      });
      im.computeBoundingSphere();
      g.add(im);
    };
    pon(tramos.filter((t) => t.ext).map((t) => ({ ...t, y: t.alto / 2 })), muroExt);
    pon(tramos.filter((t) => !t.ext).map((t) => ({ ...t, y: t.alto / 2 })), muroInt);
    pon(filos.map(([a, b, y, gr]) => ({ a, b, alto: gr, y: y + 1, gr })), oro);
    if (p.vigas.length) { // pérgola de la terraza
      const c = p.cuartos.find((x) => x.tipo === 'terraza');
      if (c) { const ys = c.poligono.map((v) => v[1]!), y0 = Math.min(...ys), y1 = Math.max(...ys), n = Math.round((y1 - y0) / 88); pon(Array.from({ length: n + 1 }, (_, k) => { const z = y0 + ((y1 - y0) * k) / n; return { a: [0, z], b: [casa.ancho, z], alto: 4, y: 95, gr: 4 }; }).concat([{ a: [0, y0], b: [0, y1], alto: 4, y: 95, gr: 4 }, { a: [casa.ancho, y0], b: [casa.ancho, y1], alto: 4, y: 95, gr: 4 }]), oro); }
    }
    pisos.set(p.id, g);
    escena.add(g);
  });

  escena.add(new AmbientLight(0xfff1d6, 0.1));
  // Una luz cálida por piso: da caída de luz, que con sol solo no habría en vista ortográfica.
  casa.pisos.forEach((_, i) => { const l = new PointLight(0xffdf9e, 260000, 1500, 1.75); l.position.set(330, i * SEP + 210, 360); escena.add(l); });
  const sol = new DirectionalLight(0xffe2a8, 1.15);
  sol.position.set(-500, 2300, 1500);
  sol.target.position.set(228, 500, 800);
  sol.castShadow = true;
  sol.shadow.mapSize.set(2048, 2048);
  Object.assign(sol.shadow.camera, { left: -1500, right: 1500, top: 1700, bottom: -1500, near: 200, far: 4500 });
  sol.shadow.bias = -0.0008;
  sol.shadow.normalBias = 3;
  escena.add(sol, sol.target);
  const contra = new DirectionalLight(0xbfd0ff, 0.5);
  contra.position.set(1800, 900, -900);
  escena.add(contra);
  r.shadowMap.autoUpdate = false;
  r.shadowMap.needsUpdate = true;

  // Luces que viajan: un solo InstancedMesh
  const TOTAL = 90;
  const cv = document.createElement('canvas');
  cv.width = cv.height = 64;
  const c2 = cv.getContext('2d')!, gr = c2.createRadialGradient(32, 32, 0, 32, 32, 32);
  gr.addColorStop(0, '#fff'); gr.addColorStop(0.2, 'rgba(255,255,255,.75)'); gr.addColorStop(1, 'rgba(255,255,255,0)');
  c2.fillStyle = gr; c2.fillRect(0, 0, 64, 64);
  luzMat.map = new CanvasTexture(cv);
  const luces = new InstancedMesh(new PlaneGeometry(44, 44), luzMat, TOTAL);
  luces.frustumCulled = false;
  luces.renderOrder = 5;
  luces.count = 0;
  escena.add(luces);

  const cam = new OrthographicCamera(-1, 1, 1, -1, 10, 9000);
  const CENTRO = new Vector3(casa.ancho / 2, 0.5 * (casa.ancho / 2 + casa.fondo / 2) - (CAJA.y + CAJA.alto / 2), casa.fondo / 2);
  let az = 0, el = 0, azM = 0, elM = 0; // giro respecto a la isométrica
  let zoom = 1, zoomM = 1;
  const foco = CENTRO.clone(), focoM = CENTRO.clone();
  let an = 1, alt = 1, escala = 1, caja = 1;

  let vuelos: { p: Vector3[]; t0: number; dura: number; largo: number[] }[] = [];
  let cuadro = 0, sucio = true, previo = 0;

  function camara() {
    const a = Math.PI / 4 + az, e = Math.atan(1 / Math.SQRT2) + el, R = 4000;
    cam.position.set(foco.x + R * Math.cos(e) * Math.sin(a), foco.y + R * Math.sin(e), foco.z + R * Math.cos(e) * Math.cos(a));
    cam.lookAt(foco);
    const w = an / escala / K / 2 / zoom, h = alt / escala / K / 2 / zoom;
    Object.assign(cam, { left: -w, right: w, top: h, bottom: -h });
    cam.updateProjectionMatrix();
    cam.updateMatrixWorld();
  }
  const v = new Vector3(), m4 = new Matrix4(), uno = new Vector3();
  const alturaDe = (s: Sitio, z: number) => Math.max(0, casa.pisos.findIndex((p) => p.id === s.piso)) * SEP + z;
  const punto = (s: Sitio, z = 46) => new Vector3(s.x, alturaDe(s, z), s.y);
  const proyecta = (s: Sitio, z = 46): [number, number] => { v.set(s.x, alturaDe(s, z), s.y).project(cam); return [((v.x + 1) / 2) * an - caja * ORILLA, ((1 - v.y) / 2) * alt]; };

  function pinta(t: number) {
    cuadro = 0;
    if (document.hidden) return;
    const dt = previo ? Math.min(64, t - previo) : 16;
    const acerca = 1 - Math.exp(-dt / 170);
    const mueve = Math.abs(azM - az) + Math.abs(elM - el) > 1e-4 || Math.abs(zoomM - zoom) > 1e-3 || foco.distanceToSquared(focoM) > 0.2;
    if (!mueve && vuelos.length && !sucio && t - previo < 30) { cuadro = requestAnimationFrame(pinta); return; } // solo luces: 30 fps
    previo = t;
    if (mueve) { az += (azM - az) * acerca; el += (elM - el) * acerca; zoom += (zoomM - zoom) * acerca; foco.lerp(focoM, acerca); }
    else { az = azM; el = elM; zoom = zoomM; foco.copy(focoM); }
    camara();
    let n = 0;
    vuelos = vuelos.filter((x) => t < x.t0 + x.dura);
    for (const x of vuelos) {
      const f = (t - x.t0) / x.dura;
      if (f < 0 || n >= TOTAL) continue;
      const d = f * x.largo[x.largo.length - 1]!;
      let k = 1;
      while (k < x.largo.length - 1 && x.largo[k]! < d) k++;
      v.lerpVectors(x.p[k - 1]!, x.p[k]!, (d - x.largo[k - 1]!) / Math.max(1e-6, x.largo[k]! - x.largo[k - 1]!));
      const s = Math.min(1, Math.min(f, 1 - f) * 7) / Math.sqrt(zoom);
      luces.setMatrixAt(n++, m4.compose(v, cam.quaternion, uno.setScalar(s)));
    }
    luces.count = n;
    luces.instanceMatrix.needsUpdate = true;
    r.render(escena, cam);
    al.cuadro(proyecta);
    sucio = false;
    if (mueve || vuelos.length) cuadro = requestAnimationFrame(pinta);
    else previo = 0;
  }
  const pide = () => { sucio = true; if (!cuadro) cuadro = requestAnimationFrame(pinta); };
  const despierta = () => { if (!document.hidden) pide(); };
  document.addEventListener('visibilitychange', despierta);
  const perdido = (e: Event) => { e.preventDefault(); al.perdio(); };
  lienzo.addEventListener('webglcontextlost', perdido);

  return {
    render: r,
    tamano(w: number, h: number) { caja = w; an = w * (1 + 2 * ORILLA); alt = h; escala = Math.min(w / CAJA.ancho, h / CAJA.alto); r.setSize(an, h, false); pide(); },
    colores(c: Colores) { oro.color = new Color(c.metal); oro.emissive = new Color(c.hondo); oro.emissiveIntensity = 0.34; luzMat.color = new Color(c.luz); sol.color = new Color(c.luz); pide(); },
    girar(dx: number, dy: number) { azM = Math.max(-0.6, Math.min(0.6, azM - dx * 0.004)); elM = Math.max(-0.25, Math.min(0.42, elM + dy * 0.003)); al.animando(500); pide(); },
    centrar() { azM = elM = 0; pide(); },
    volar(piso: string | null) {
      pisos.forEach((g, id) => { g.visible = !piso || id === piso; });
      r.shadowMap.needsUpdate = true;
      zoomM = piso ? 1.62 : 1;
      if (piso) focoM.set(casa.ancho / 2, casa.pisos.findIndex((p) => p.id === piso) * SEP, casa.fondo / 2); else focoM.copy(CENTRO);
      azM = elM = 0;
      al.animando(900);
      pide();
    },
    ola(rutas: Ruta[]) {
      if (document.hidden || vuelos.length) return;
      const orden = [...rutas].sort((a, b) => b.entra + b.sale - a.entra - a.sale), t = performance.now();
      const N = Math.min(TOTAL, orden.length * 3);
      for (let i = 0; i < N; i++) {
        const x = orden[i % orden.length]!, vuelta = Math.floor(i / orden.length), baja = (vuelta % 2 === 0) === x.entra >= x.sale;
        const p = x.cable ? [punto(x.a), punto(x.a, 4), punto({ ...x.a, x: x.b.x }, 4), punto({ ...x.b, piso: x.a.piso }, 4), ...(x.a.piso !== x.b.piso ? [punto(x.b, 4)] : []), punto(x.b)] : [punto(x.a), punto(x.b)];
        if (baja) p.reverse();
        const largo = [0];
        for (let k = 1; k < p.length; k++) largo.push(largo[k - 1]! + p[k]!.distanceTo(p[k - 1]!));
        vuelos.push({ p, largo, t0: t + (i % orden.length) * 45 + vuelta * 560, dura: Math.max(900, Math.min(3400, largo[largo.length - 1]! * 2.6)) });
      }
      al.animando(3000);
      pide();
    },
    soltar() {
      cancelAnimationFrame(cuadro);
      document.removeEventListener('visibilitychange', despierta);
      lienzo.removeEventListener('webglcontextlost', perdido);
      escena.traverse((o) => { if (o instanceof Mesh) (o.geometry as BufferGeometry).dispose(); });
      for (const m of [oro, piedra, muroExt, muroInt, luzMat]) m.dispose();
      luzMat.map?.dispose();
      escena.environment?.dispose();
      cuarto.dispose();
      r.dispose();
    },
  };
}
