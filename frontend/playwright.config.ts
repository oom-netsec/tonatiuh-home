import { defineConfig } from '@playwright/test';

// Chromium del sistema: no se baja ningún navegador. Pide `npm run build` antes.
export default defineConfig({
  testDir: 'pruebas/navegador',
  fullyParallel: true,
  workers: 4,
  timeout: 45_000,
  reporter: [['list']],
  // Lo que mide tiempos (rendimiento.spec.ts) va después de todo lo demás, sin otras pruebas a la vez. Sola: npx playwright test rendimiento.spec.ts --no-deps.
  projects: [{ name: 'pantallas', testIgnore: /rendimiento\.spec\.ts/ }, { name: 'rendimiento', testMatch: /rendimiento\.spec\.ts/, dependencies: ['pantallas'] }],
  use: { launchOptions: { executablePath: process.env.CHROMIUM ?? '/usr/bin/chromium-browser' }, viewport: { width: 1366, height: 1024 }, locale: 'es-MX', timezoneId: 'Etc/GMT+6' },
});
