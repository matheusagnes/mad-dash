import { defineConfig } from '@playwright/test';
import base from './playwright.config';

// Own fictional users/organizations; never uses or reseeds the default demo.
export default defineConfig({
  ...base,
  globalSetup: undefined,
  testIgnore: [],
  testMatch: '**/operational-monitoring.spec.ts',
  workers: 1,
  webServer: process.env.PLAYWRIGHT_OPERATIONS_EXTERNAL_SERVER === '1' ? undefined : base.webServer,
});
