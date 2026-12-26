// What the server that e2e/backend.sh started can be told, beside its API.
import { execFileSync } from 'node:child_process';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

const port = new URL(process.env.PLAYWRIGHT_API_URL ?? 'http://127.0.0.1').port;

/** The directory of that server, with its database and its files. */
export const directory = join(tmpdir(), `mad-dash-e2e-${port}`);

/** Opens the metrics of the isolated suite. */
export const metricsToken = 'only-of-this-test';

/** Runs backend-go/tests/browser with the settings of that server. */
export function tell(...args: string[]): string {
  return execFileSync(join(directory, 'browser'), args, {
    cwd: directory,
    env: { PATH: process.env.PATH, APP_BASE_PATH: directory },
    encoding: 'utf8',
    timeout: 30_000,
  }).trim();
}
