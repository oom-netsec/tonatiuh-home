import { execFileSync } from 'node:child_process';
import adapter from '@sveltejs/adapter-static';
import { sveltekit } from '@sveltejs/kit/vite';
import { defineConfig } from 'vitest/config';

// Versión fija: el mismo commit da los mismos bytes. La imagen se arma sin .git, así que Release la pasa por TONATIUH_VERSION.
function version(): string {
  const v = process.env.TONATIUH_VERSION?.trim();
  if (v) return v;
  try { return execFileSync('git', ['rev-parse', '--short=12', 'HEAD'], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore'] }).trim(); } catch { return 'sin-commit'; }
}
const api = process.env.API ?? 'http://127.0.0.1:4010';

export default defineConfig({
  plugins: [
    {
      // El anunciador de SvelteKit trae style="" en su plantilla y la CSP lo rechaza: su estilo vive en app.css.
      name: 'sin-estilo-en-linea',
      enforce: 'pre',
      transform: (codigo, id) => (id.includes('/runtime/components/root.svelte') ? codigo.replace(/style="position: absolute[^"]*"/, '') : null),
    },
    sveltekit({
      compilerOptions: { runes: ({ filename }) => (filename.includes('node_modules') ? undefined : true) },
      adapter: adapter({ fallback: 'index.html', precompress: true }),
      paths: { relative: false },
      version: { name: version() },
    }),
  ],
  build: { target: 'es2022', assetsInlineLimit: 0 }, // sin data: en la CSP
  server: { proxy: { '/api': api }, fs: { allow: ['..'] } },
  test: { setupFiles: ['pruebas/unidad/idioma.setup.ts'], include: ['pruebas/unidad/**/*.test.ts'], environment: 'node' },
});
