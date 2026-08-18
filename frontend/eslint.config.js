import js from '@eslint/js';
import globals from 'globals';
import reactHooks from 'eslint-plugin-react-hooks';
import reactRefresh from 'eslint-plugin-react-refresh';
import tseslint from 'typescript-eslint';
import { defineConfig, globalIgnores } from 'eslint/config';

export default defineConfig([
  globalIgnores(['dist', 'node_modules', 'coverage', 'playwright-report', 'test-results']),
  {
    files: ['**/*.{ts,tsx}'],
    extends: [
      js.configs.recommended,
      tseslint.configs.recommended,
      reactHooks.configs.flat.recommended,
      reactRefresh.configs.vite,
    ],
    languageOptions: {
      ecmaVersion: 2023,
      globals: globals.browser,
    },
  },
  {
    // Node-side files: build scripts and tool configs.
    files: ['scripts/**/*.mjs', '*.config.{js,ts,mjs}'],
    extends: [js.configs.recommended],
    languageOptions: {
      ecmaVersion: 2023,
      globals: globals.node,
    },
  },
  {
    // Ported ~verbatim from the reference codebase (plan M0: translate
    // comments, do not restructure). The "latest ref" idiom
    // (`ref.current = value` during render) predates the react-hooks v7
    // `refs` rule; exempting the ported dirs beats rewriting the ports.
    files: ['src/shared/blocks/**', 'src/shared/bridge/**', 'src/shared/export/**'],
    rules: {
      'react-hooks/refs': 'off',
    },
  },
  {
    // shadcn-style primitives and app plumbing export variants/hooks next to
    // components — fast-refresh purity does not apply there.
    files: ['src/shared/ui/**/*.tsx', 'src/app/**/*.tsx', 'src/features/**/*.tsx', 'src/embed/**/*.tsx', 'src/public-page/**/*.tsx'],
    rules: {
      'react-refresh/only-export-components': 'off',
    },
  },
]);
