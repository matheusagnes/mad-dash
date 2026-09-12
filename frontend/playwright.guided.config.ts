import { defineConfig } from '@playwright/test';
import base from './playwright.config';

// Uses the isolated business/monitoring fixture, without reseeding the ordinary demo.
export default defineConfig({
  ...base,
  globalSetup: undefined,
  testIgnore: [],
  testMatch: '**/guided-questions.spec.ts',
  workers: 1,
  webServer: process.env.PLAYWRIGHT_GUIDED_EXTERNAL_SERVER === '1' ? undefined : base.webServer,
});
