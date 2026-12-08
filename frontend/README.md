# Frontend de Tonatiuh

SvelteKit estático + Svelte 5 + TypeScript estricto. Se sirve como archivos: la Pi no dibuja nada.

```bash
source ../release/entorno.sh && npm ci
npm run simular            # API simulada con estado y datos inventados, :4010 (usuarios admin y lector; PIN cualquiera menos 9999 y 8888)
npm run dev                # desarrollo; API=http://… para otra API
npm run build && npm run servir   # lo compilado con la CSP de verdad, en http://localhost:4173
```

| Comando | Qué hace |
|---|---|
| `npm run check` · `npm run lint` | Tipos y estilo, sin avisos |
| `npm test` | Unidad y reglas sobre el CSS |
| `npm run navegador` | Playwright con `/usr/bin/chromium-browser` (pide `build` antes) |
| `npm run real` | Lo mismo contra los tres servicios de verdad y aparatos de mentira, en una red aislada (unos 10 min; pide Go; `BACKEND=carpeta` ensaya otro backend) |
| `npm run pesar` | JS inicial en kB gzip; falla si pasa de 200 |
| `npm run medir` | fps, reposo y memoria por aparato y nivel (unos 8 min) |
| `npm run identica` | Compila dos veces y compara byte a byte (`TONATIUH_VERSION` fija la versión) |
| `LARGA=8 npx playwright test v11 -g 24/7` | Pared larga, unos 4 min |
| `npm run capturas` | Rehace `docs/screenshots/` (inglés) y `docs/es/capturas/` (español) |

**Dónde está cada cosa.** `herramientas/generar.mjs` saca del contrato los tipos, quién puede qué y los eventos; de `casa.yaml`, la maqueta; y del logo, sus capas.
`src/lib/api` cliente y SSE · `src/lib/estado` sesión, vivo, niveles, lecturas · `src/lib/casa` isométrica, 3D, planos, pared · `src/lib/red` editor y switch ·
`src/lib/equipos` · `src/lib/operacion` comparación · `src/lib/camaras` go2rtc.

**Reglas que las pruebas hacen cumplir.** Solo se anima `transform` y `opacity`; nada infinito; sin filtros ni desenfoques; sin WebGL fuera del 3D; quieto u oculto, cero
cuadros; sin `style=""` en plantillas ni direcciones de fuera (CSP sin `unsafe-inline`). Un movimiento nuevo avisa con `nivel.animando(ms)` para que se mida.

**Al desplegar.** La puerta manda la CSP de `herramientas/servir.mjs`, sirve `.br`/`.gz`, `index.html` para toda ruta desconocida, y caché larga solo en `/_app/immutable/`.
