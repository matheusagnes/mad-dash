import { defineConfig } from '@playwright/test';
import base from './playwright.operations.config';

export default defineConfig({ ...base, testMatch: '**/overdue-routines.spec.ts' });
