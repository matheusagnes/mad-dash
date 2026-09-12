import { defineConfig } from '@playwright/test';
import base from './playwright.config';

export default defineConfig({
  ...base,
  globalSetup: undefined,
  testIgnore: [],
  testMatch: '**/forced-colors.spec.ts',
  workers: 1,
  webServer: undefined,
  use: {
    ...base.use,
    baseURL: process.env.PLAYWRIGHT_BASE_URL || 'http://127.0.0.1:18773',
    locale: 'pt-BR',
    trace: 'off',
  },
});
