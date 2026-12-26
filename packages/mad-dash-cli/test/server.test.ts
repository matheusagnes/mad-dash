/**
 * Against a real server, with the content of `db:seed demo`:
 * MAD_DASH_TEST_URL=http://localhost:8000 npm test
 */
import { mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { expect, it, vi } from 'vitest';
import { run } from '../src/commands';
import { readFiles } from '../src/files';

const url = process.env.MAD_DASH_TEST_URL;

async function person(path: string, body: unknown, token?: string) {
  const response = await fetch(`${url}/api/v1${path}`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Accept: 'application/json',
      ...(token === undefined ? {} : { Authorization: `Bearer ${token}` }),
    },
    body: JSON.stringify(body),
  });
  expect(response.ok, await response.clone().text()).toBe(true);
  return ((await response.json()) as { data: Record<string, string> }).data;
}

it.skipIf(url === undefined)('takes the content out and puts a change back', async () => {
  const { token } = await person('/auth/login', { email: 'demo@mad-dash.dev', password: 'mad-dash-demo' });
  const { key } = await person(
    '/organizations/current/api-keys',
    { name: 'CLI test', role: 'admin', ttlDays: 1, scopes: ['code:write'] },
    token,
  );
  const folder = await mkdtemp(join(tmpdir(), 'mad-dash-cli-'));
  vi.stubEnv('MAD_DASH_URL', url);
  vi.stubEnv('MAD_DASH_API_KEY', key);
  let out = '';
  vi.spyOn(process.stdout, 'write').mockImplementation((text) => {
    out += String(text);
    return true;
  });
  const counts = async () => {
    out = '';
    await run(['plan', folder, '--json']);
    return (JSON.parse(out) as { counts: Record<string, number> }).counts;
  };
  try {
    await run(['export', folder]);
    expect(await counts()).toMatchObject({ created: 0, updated: 0, conflict: 0 });

    const card = Object.keys(await readFiles(folder)).find((name) => name.startsWith('cards/'))!;
    const before = await readFile(join(folder, card), 'utf8');
    await writeFile(join(folder, card), before.replace(/^name: .*$/m, 'name: Changed by the CLI'));
    expect(await counts()).toMatchObject({ updated: 1 });
    await run(['import', folder, '--yes']);
    expect(await counts()).toMatchObject({ updated: 0 });

    await writeFile(join(folder, card), before);
    await run(['import', folder, '--yes']);
  } finally {
    vi.restoreAllMocks();
    vi.unstubAllEnvs();
    await rm(folder, { recursive: true, force: true });
  }
}, 60_000);
