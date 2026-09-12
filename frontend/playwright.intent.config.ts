import { defineConfig } from '@playwright/test';
import base from './playwright.guided.config';

export default defineConfig({
  ...base,
  testMatch: '**/onboarding-intent.spec.ts',
});
