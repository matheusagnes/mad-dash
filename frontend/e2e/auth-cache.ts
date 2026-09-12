// Demo-token disk cache shared by global-setup (writer) and helpers (reader).
// Reuse one demo session across non-auth specs and scope it to the API endpoint.
import { mkdirSync, readFileSync, statSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { createHash } from 'node:crypto';
import { fileURLToPath } from 'node:url';

export const DEMO_EMAIL = 'demo@mad-dash.dev';
export const DEMO_PASSWORD = 'mad-dash-demo';

const endpoint = process.env.PLAYWRIGHT_API_URL || 'http://127.0.0.1:8000';
const endpointKey = createHash('sha256').update(endpoint).digest('hex').slice(0, 12);
const TOKEN_CACHE = join(
  dirname(fileURLToPath(import.meta.url)),
  '.auth',
  `demo-token-${endpointKey}.json`,
);
const TOKEN_CACHE_TTL_MS = 10 * 60 * 1000;

export function readCachedToken(): string | null {
  try {
    if (Date.now() - statSync(TOKEN_CACHE).mtimeMs < TOKEN_CACHE_TTL_MS) {
      return (JSON.parse(readFileSync(TOKEN_CACHE, 'utf8')) as { token: string }).token;
    }
  } catch {
    // Missing or unreadable — caller mints a fresh one.
  }
  return null;
}

export function writeCachedToken(token: string): void {
  mkdirSync(dirname(TOKEN_CACHE), { recursive: true });
  writeFileSync(TOKEN_CACHE, JSON.stringify({ token }));
}
