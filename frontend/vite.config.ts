import { execFileSync } from 'node:child_process';
import adapter from '@sveltejs/adapter-static';
import { sveltekit } from '@sveltejs/kit/vite';
import { defineConfig } from 'vitest/config';

// Fixed version: the same commit gives the same bytes. The image is built without .git, so Release passes it in TONATIUH_VERSION.
function version(): string {
  const v = process.env.TONATIUH_VERSION?.trim();
  if (v) return v;
  try { return execFileSync('git', ['rev-parse', '--short=12', 'HEAD'], { encoding: 'utf8', stdio: ['ignore', 'pipe', 'ignore'] }).trim(); } catch { return 'no-commit'; }
}
const api = process.env.API ?? 'http://127.0.0.1:4010';

export default defineConfig({
  plugins: [
    {
      // SvelteKit's announcer has style="" in its template and the CSP rejects it: its style lives in app.css.
      name: 'in-line-no-style',
      enforce: 'pre',
      transform: (code, id) => (id.includes('/runtime/components/root.svelte') ? code.replace(/style="position: absolute[^"]*"/, '') : null),
    },
    sveltekit({
      compilerOptions: { runes: ({ filename }) => (filename.includes('node_modules') ? undefined : true) },
      adapter: adapter({ fallback: 'index.html', precompress: true }),
      paths: { relative: false },
      version: { name: version() },
    }),
  ],
  build: { target: 'es2022', assetsInlineLimit: 0 }, // no data: in the CSP
  server: { proxy: { '/api': api }, fs: { allow: ['..'] } },
  test: { setupFiles: ['tests/unit/language.setup.ts'], include: ['tests/unit/**/*.test.ts'], environment: 'node' },
});
