// Una pieza suelta de la interfaz, sin la app alrededor: para lo que todavía no tiene vista.
import { svelte } from '@sveltejs/vite-plugin-svelte';
import { build } from 'vite';

let hecho: Promise<string> | undefined;
export const banco = () => (hecho ??= (async () => {
  const V = '\0banco';
  const r = await build({
    configFile: false, logLevel: 'silent', root: process.cwd(),
    plugins: [{ name: 'entrada', resolveId: (i) => (i === 'banco' ? V : null), load: (i) => (i === V ? `import { mount } from 'svelte'; import B from '/pruebas/navegador/banco/Banco.svelte'; mount(B, { target: document.body });` : null) }, svelte({ configFile: false, compilerOptions: { runes: true } })],
    build: { write: false, minify: false, rollupOptions: { input: 'banco', output: { format: 'iife' } } },
  });
  const s = (Array.isArray(r) ? r[0]! : r) as { output: { type: string; fileName: string; code?: string; source?: string | Uint8Array }[] };
  const js = s.output.find((x) => x.type === 'chunk')!.code!, css = s.output.filter((x) => x.fileName.endsWith('.css')).map((x) => String(x.source)).join('\n');
  return `<!doctype html><html lang="es"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>banco</title><style>:root{--luz:#f6e2a8;--filo-fuerte:#555}body{margin:0;background:#08080a;color:#eee}.solo-lector{position:absolute;width:1px;height:1px;overflow:hidden;clip-path:inset(50%)}${css}</style><body><script>${js.replaceAll('</script', '<\\/script')}</script></body></html>`;
})());
