import { defineConfig } from '@playwright/test';
import base from './playwright.process-activity.config';

export default defineConfig({ ...base, testMatch: '**/recovery-status.spec.ts' });
