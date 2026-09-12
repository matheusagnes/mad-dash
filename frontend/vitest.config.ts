import { defineConfig } from 'vitest/config';
import react from '@vitejs/plugin-react';
import path from 'node:path';

export default defineConfig({
  plugins: [react()],
  resolve: {
    dedupe: ['react', 'react-dom'],
    alias: {
      '@': path.resolve(import.meta.dirname, './src'),
      '@mad-dash/react': path.resolve(
        import.meta.dirname,
        '../packages/mad-dash-react/src/index.ts',
      ),
    },
  },
  server: {
    fs: {
      allow: [
        import.meta.dirname,
        path.resolve(import.meta.dirname, '../packages/mad-dash-react/src'),
        path.resolve(import.meta.dirname, '../examples/customer-portal'),
      ],
    },
  },
  test: {
    passWithNoTests: true,
    // Two projects: pure logic runs in node (fast), component tests in jsdom.
    // Convention: *.test.ts → node, *.test.tsx → jsdom.
    projects: [
      {
        extends: true,
        test: {
          name: 'node',
          environment: 'node',
          include: ['src/**/*.test.ts'],
        },
      },
      {
        extends: true,
        test: {
          name: 'jsdom',
          environment: 'jsdom',
          include: ['src/**/*.test.tsx'],
          setupFiles: ['./src/test/setup.ts'],
        },
      },
    ],
  },
});
