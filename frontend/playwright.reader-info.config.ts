import { defineConfig } from '@playwright/test';
import base from './playwright.guided.config';
export default defineConfig({ ...base, testMatch: '**/reader-info.spec.ts', timeout: 60000 });
