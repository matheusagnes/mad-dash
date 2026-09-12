import { defineConfig } from '@playwright/test';
import base from './playwright.guided.config';

export default defineConfig({ ...base, testMatch: '**/category-colors.spec.ts', timeout: 60000 });
