// Las seis secciones, la pared y la entrada, con cada cuenta, contra los servicios de verdad.
import { expect, espiar, hasta, ir, test, type Rol, PREVISTAS } from './base';

// Lo que nunca debe leerse en pantalla: campos nulos, JSON, claves internas, identificadores, fechas rotas.
const CRUDO = /undefined|\bnull\b|\bNaN\b|Invalid Date|\[object|\{"|\[\]|\ben_uso\b|\bin_progress\b|rolRed|ipEsperada|seApagaAProposito|[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-|\b(?:net|ap|sw|pc|pi)\.[A-Za-z]|\bDvr\b|— %|-100 dBm|−100|(?<![\d.,])0 Mb\/s|SNR 0|\b1 equipos|5 GHz, 0\b/;
// Respuestas que son parte del trato con el backend (docs/estado/frontend.md).
const ESPERADAS = [/^503 GET \/api\/v1\/camaras\/[0-9a-f-]+\/flujo/,
  /^404 GET \/api\/v1\/operacion\/metricas\/wifi/, ...PREVISTAS]; // quien nunca estuvo en el Wi-Fi; cámaras aún sin contraseña; y lo previsto (base.ts)

async function rutas(casa: any) {
  const eq = (await casa.pedir('admin', 'GET', '/equipos')).datos as { id: string }[];
  return ['/', '/red', '/red/switch', '/red/switch/plantilla?puerto=Gi0%2F9&plantilla=pc', '/operacion/auditoria', '/red/wifi', '/red/distancia', '/red/vecinos', '/red/direcciones', '/equipos', '/equipos/por-aprobar', '/equipos/en-tu-red', '/equipos/presencia', '/red/expediente/00:00:5e:00:53:aa', '/red/expediente/00:00:5e:00:53:ab', '/red/expediente/00:00:5e:00:53:53', '/equipos/aparatos', '/equipos/guias', '/equipos/alta', ...eq.map((e) => `/equipos/${e.id}`), '/camaras', '/operacion', '/operacion/incidentes', '/operacion/tiempo', '/operacion/respaldos', '/operacion/cambios', '/operacion/bitacora', '/operacion/proveedor', '/operacion/energia', '/operacion/metricas', '/paneles', '/red/programados', '/operacion/reporte', '/operacion/tendencias', '/ajustes', '/ajustes/usuarios', '/ajustes/sesiones', '/ajustes/pared', '/ajustes/fuentes', '/ajustes/acerca'];
}

test('entrada: contraseña mala, buena, salir y secciones con el teclado', async ({ page, casa, espia }) => {
  await page.goto(casa.base);
  await page.getByLabel('Usuario').fill('admin');
  await page.getByLabel('Contraseña').fill('no es esta');
  await page.keyboard.press('Enter');
  await expect(page.getByRole('alert')).not.toBeEmpty();
  console.log('  contraseña mala:', await page.getByRole('alert').innerText());
  await page.getByLabel('Contraseña').fill(casa.claves.admin);
  await page.keyboard.press('Enter');
  for (const s of ['Red', 'Equipos', 'Cámaras', 'Operación', 'Ajustes', 'Casa']) {
    await page.getByRole('navigation', { name: 'Secciones' }).getByRole('link', { name: s }).click();
    await expect(page.locator('h1').first()).toBeVisible();
  }
  await page.getByRole('button', { name: /Cuenta de/ }).click();
  await page.getByRole('button', { name: 'Salir' }).click();
  await expect(page.getByRole('button', { name: 'Entrar' })).toBeVisible();
  expect(espia.quejas).toEqual([]);
  expect(espia.respuestas.map((x) => `${x.estado} ${x.metodo} ${x.ruta}`).filter((x) => !/^401 .*\/sesion$/.test(x) && !/^503 GET .*\/primer-arranque$/.test(x))).toEqual([]); // sin puerta en el ensayo no hay CA: sin_datos.ca
});

for (const rol of ['admin', 'lector', 'pared'] as Rol[])
  test(`${rol}: todas las vistas sin errores, sin 4xx ni 5xx inesperados y sin texto crudo`, async ({ browser, casa }) => {
    test.setTimeout(180_000);
    const c = await browser.newContext({ viewport: { width: 1366, height: 1024 }, locale: 'es', timezoneId: 'UTC' });
    await casa.sesion(c, rol, rol === 'lector' ? { tema: 'marfil', nivel: 'plus' } : {});
    const p = await c.newPage(), e = espiar(p), mal: string[] = [];
    for (const r of rol === 'pared' ? ['/pared'] : await rutas(casa)) {
      e.quejas.length = e.respuestas.length = 0;
      await ir(p, casa, r);
      await expect(p.locator('[aria-busy=true]')).toHaveCount(0);
      await p.waitForTimeout(350);
      const t = await p.locator('body').innerText(), x = CRUDO.exec(t);
      if (x) mal.push(`${r}: texto crudo «${t.slice(Math.max(0, x.index - 25), x.index + 45).replaceAll('\n', ' ')}»`);
      mal.push(...e.quejas.map((q) => `${r}: ${q}`), ...e.respuestas.filter((y) => !ESPERADAS.some((z) => z.test(`${y.estado} ${y.metodo} ${y.ruta}`))).map((y) => `${r}: ${y.estado} ${y.metodo} ${y.ruta} ${y.cuerpo.trim()}`));
    }
    await c.close();
    expect(mal).toEqual([]);
  });

test('un equipo que nunca se ha visto lo dice en calma, sin «Reintentar»', async ({ page, casa }) => {
  await casa.sesion(page.context(), 'lector');
  const sw = (await casa.pedir('lector', 'GET', '/equipos')).datos.find((e: any) => e.tipo === 'switch');
  await ir(page, casa, `/equipos/${sw.id}`);
  await expect(page.getByText('Sin historial todavía.')).toBeVisible();
  await expect(page.getByRole('button', { name: 'Reintentar' })).toHaveCount(0);
});

test('las fuentes y las métricas salen con nombre', async ({ page, casa }) => {
  await hasta('el consumo, que necesita dos lecturas', async () => (await casa.pedir('lector', 'GET', '/ajustes/fuentes')).some((f: any) => f.id === 'consumo'), 90_000);
  await casa.sesion(page.context(), 'lector');
  await ir(page, casa, '/ajustes/fuentes');
  for (const n of ['Cámaras', 'Computadora', 'Consumo del módem', 'Controlador Wi-Fi', 'Vigilancia', 'Redes vecinas']) await expect(page.locator('td.principal', { hasText: n })).toHaveCount(1);
  await hasta('la métrica de la computadora', async () => (await casa.pedir('lector', 'GET', '/operacion/metricas')).some((k: string) => /^pc\..*cpu$/.test(k)));
  await ir(page, casa, '/operacion/metricas');
  const o = await page.getByLabel('Medición').locator('option').allInnerTexts();
  expect(o).toContain('Procesador de Computadora de ejemplo');
  expect(o).toContain('Entra por Gi0/1');
  expect(o.filter((x) => /\.[a-z]/.test(x))).toEqual([]);
  const cpu = page.waitForResponse((x) => /metricas\/pc\./.test(x.url()));
  await ir(page, casa, '/equipos/aparatos');
  expect((await cpu).status()).toBe(200);
});

test('cámaras: el estado es el de cada cámara y, sin video, lo dice', async ({ page, casa, espia }) => {
  await casa.sesion(page.context(), 'admin');
  const eq = (await casa.pedir('admin', 'GET', '/equipos')).datos;
  for (const n of ['Cámara ejemplo', 'DVR ejemplo']) await casa.pedir('admin', 'PUT', `/equipos/${eq.find((e: any) => e.nombre === n).id}/secreto`, { usuario: 'camara', contrasena: 'de-ensayo-123' }, true).catch((x) => console.log('  secreto:', String(x)));
  await hasta('las cámaras en línea', async () => (await casa.pedir('lector', 'GET', '/camaras')).some((c: any) => c.estado === 'ok'), 90_000);
  await ir(page, casa, '/camaras');
  const l = await casa.pedir('lector', 'GET', '/camaras');
  const T: Record<string, string> = { ok: 'En línea', aviso: 'Con aviso', caido: 'Caído', desconocido: 'Sin dato' };
  for (const c of l) await expect(page.locator('.camara', { hasText: c.nombre }).locator('.est')).toContainText(T[c.estado]!);
  const r = page.waitForResponse((x) => x.url().includes('/flujo'));
  await page.getByRole('button', { name: `Ver ${l[0].nombre} en grande` }).click();
  const f = await r;
  expect(f.status()).toBe(200);
  console.log('  flujo:', JSON.stringify({ ...(await f.json()) }).replace(/clave=[^"&]+/g, 'clave=…'));
  await expect(page.locator('dialog .dice')).toBeVisible({ timeout: 15_000 });
  expect(espia.quejas).toEqual([]);
});

for (const [ancho, alto] of [[1366, 1024], [1920, 1080], [1180, 820]] as const)
  test(`nada tapa ni encima el texto de Casa ni de la pared a ${ancho}×${alto}`, async ({ page, casa }) => {
    await page.setViewportSize({ width: ancho, height: alto });
    await casa.sesion(page.context(), 'lector');
    const tapados = (sel: string) => page.evaluate((s) => {
      const cajas = [...document.querySelectorAll(s)].flatMap((e) => { const w = document.createTreeWalker(e, NodeFilter.SHOW_TEXT), r: { t: string; b: DOMRect }[] = []; for (let n = w.nextNode(); n; n = w.nextNode()) { if (!n.textContent!.trim() || n.parentElement!.closest('.solo-lector, [aria-hidden=true]')) continue; const g = document.createRange(); g.selectNodeContents(n); r.push({ t: n.textContent!.trim(), b: g.getBoundingClientRect() }); } return r; });
      const malos: string[] = [];
      const rot = [...document.querySelectorAll('.escena .piso')].filter((x) => getComputedStyle(x).visibility !== 'hidden').map((x) => ({ t: x.textContent!.trim(), b: x.getBoundingClientRect() }));
      for (const c of cajas) for (const o of rot) if (c.b.left < o.b.right - 1 && o.b.left < c.b.right - 1 && c.b.top < o.b.bottom - 1 && o.b.top < c.b.bottom - 1) malos.push(`${c.t} × ${o.t}`);
      return malos;
    }, sel);
    await ir(page, casa, '/');
    await page.waitForTimeout(800);
    expect(await tapados('.lado, .dicho')).toEqual([]);
    const c2 = await page.context().browser()!.newContext({ viewport: { width: ancho, height: alto } });
    await casa.sesion(c2, 'pared');
    const p = await c2.newPage();
    await ir(p, casa, '/pared');
    await p.waitForTimeout(800);
    // la casa pinta encima de lo que quede debajo: cada renglón de la derecha debe ser lo de hasta arriba
    const abajo = await p.evaluate(() => {
      document.querySelector('.escena')!.setAttribute('data-prueba', '');
      const hoja = new CSSStyleSheet(); hoja.replaceSync('.escena[data-prueba], .escena[data-prueba] * { pointer-events: auto !important; }'); document.adoptedStyleSheets = [...document.adoptedStyleSheets, hoja];
      return [...document.querySelectorAll('.lateral li, .lateral h2, .izq h1, .izq dd, .izq .hora')].filter((e) => { const b = e.getBoundingClientRect(); return [4, b.width / 2, b.width - 4].some((x) => document.elementFromPoint(b.left + x, b.top + b.height / 2)?.closest('.escena')); }).map((e) => (e as HTMLElement).innerText.slice(0, 30));
    });
    await c2.close();
    expect(abajo).toEqual([]);
  });
