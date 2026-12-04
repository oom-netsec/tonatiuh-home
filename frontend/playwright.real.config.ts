import { defineConfig } from '@playwright/test';
import base from './playwright.config';

// Contra los servicios de verdad (ensayo/real.sh): una sola casa, en orden.
export default defineConfig({ ...base, testDir: 'pruebas/real', fullyParallel: false, workers: 1, timeout: 120_000, maxFailures: 0 });
