// Demo-token disk cache shared by global-setup (writer) and helpers (reader).
// Rationale: the backend throttles auth at 5/min per IP (md-auth); minting the
// token exactly once per run — and reusing it across runs while fresh — keeps
// the whole suite within budget even with retries.
import { mkdirSync, readFileSync, statSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

export const DEMO_EMAIL = 'demo@mad-dash.dev';
export const DEMO_PASSWORD = 'mad-dash-demo';

const TOKEN_CACHE = join(dirname(fileURLToPath(import.meta.url)), '.auth', 'demo-token.json');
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
