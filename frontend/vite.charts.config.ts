import { defineConfig } from 'vite';
import path from 'node:path';
import { intlData } from './src/server/intl-data';

/** One file with the charts for the server, which finds it beside the studio. */
export default defineConfig({
  resolve: { alias: { '@': path.resolve(import.meta.dirname, './src') } },
  define: {
    __INTL__: JSON.stringify(intlData()),
    'process.env.NODE_ENV': '"production"',
  },
  publicDir: false,
  build: {
    outDir: 'dist/server',
    target: 'es2018',
    lib: {
      entry: path.resolve(import.meta.dirname, 'src/server/charts.ts'),
      name: 'charts',
      formats: ['iife'],
      fileName: () => 'charts.js',
    },
  },
});
