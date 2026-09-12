import { defineConfig } from '@playwright/test';
import base from './playwright.guided.config';

export default defineConfig({
  ...base,
  testMatch: ['**/reflow.spec.ts', '**/reduced-motion.spec.ts'],
  timeout: 120000,
});
