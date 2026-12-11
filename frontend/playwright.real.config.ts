import { defineConfig } from '@playwright/test';
import base from './playwright.config';

// Against the real services (rehearsal/real.sh): a single home, in order.
export default defineConfig({ ...base, testDir: 'tests/real', fullyParallel: false, workers: 1, timeout: 120_000, maxFailures: 0 });
