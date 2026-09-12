import { defineConfig } from '@playwright/test';
import base from './playwright.config';

export default defineConfig({
  ...base,
  globalSetup: undefined,
  testIgnore: [],
  testMatch: '**/process-activity.spec.ts',
  workers: 1,
  webServer: undefined,
  use: { ...base.use, baseURL: 'http://127.0.0.1:18776', trace: 'off' },
});
