import { defineConfig } from '@playwright/test';
import base from './playwright.guided.config';

export default defineConfig({ ...base, testMatch: '**/kit-reader-notes.spec.ts', timeout: 60000 });
