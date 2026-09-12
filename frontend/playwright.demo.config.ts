import { defineConfig } from '@playwright/test';
import base from './playwright.config';

// Dedicated MD_DEMO_MODE instance: no seeded login and no ordinary auth tests.
export default defineConfig({
  ...base,
  globalSetup: undefined,
  testIgnore: [],
  testMatch: '**/demo-sessions.spec.ts',
  workers: 1,
  webServer: process.env.PLAYWRIGHT_DEMO_EXTERNAL_SERVER === '1' ? undefined : base.webServer,
});
