import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';
import { fileURLToPath } from 'node:url';
import config from './config.json' with { type: 'json' };

// Only this portal runs scripts here, and only mad-dash opens in an iframe. Send the same header
// in production, without the styles in the page if yours has none.
const policy = [
  "default-src 'self'",
  "style-src 'self' 'unsafe-inline'",
  `frame-src ${new URL(config.baseUrl).origin}`,
  "base-uri 'none'",
  "object-src 'none'",
  "frame-ancestors 'none'",
].join('; ');

export default defineConfig({
  plugins: [react()],
  resolve: {
    dedupe: ['react', 'react-dom'],
    alias: { '@mad-dash/react': fileURLToPath(new URL('../../packages/mad-dash-react/src/index.ts', import.meta.url)) },
  },
  server: {
    proxy: { '/api': 'http://127.0.0.1:4001' },
    headers: { 'Content-Security-Policy': policy },
    hmr: false, // it writes a script in the page, which the policy refuses
  },
});
