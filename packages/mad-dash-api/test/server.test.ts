/**
 * Against a real server, with the content of `db:seed demo`:
 * MAD_DASH_TEST_URL=http://localhost:8000 npm test
 */
import { expect, it } from 'vitest';
import { createClient } from '../src';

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

it.skipIf(url === undefined)('creates and reads a dashboard with a key', async () => {
  const { token } = await person('/auth/login', {
    email: 'demo@mad-dash.dev',
    password: 'mad-dash-demo',
  });
  const { key } = await person(
    '/organizations/current/api-keys',
    { name: 'Client test', role: 'editor', ttlDays: 1, scopes: ['dashboards:write'] },
    token,
  );
  const client = createClient({ url: url!, key: key! });

  const created = await client.POST('/api/v1/dashboards', { body: { name: 'Made by a client' } });
  const ulid = created.data!.data.ulid;
  const read = await client.GET('/api/v1/dashboards/{ulid}', { params: { path: { ulid } } });
  expect(read.data!.data.name).toBe('Made by a client');
  await client.PATCH('/api/v1/dashboards/{ulid}', {
    params: { path: { ulid } },
    body: { name: 'Changed by a client' },
  });
  const list = await client.GET('/api/v1/dashboards');
  expect(list.data!.data.map((one) => one.name)).toContain('Changed by a client');

  await expect(client.GET('/api/v1/datasources')).rejects.toMatchObject({
    status: 403,
    details: { scope: 'sources:read' },
  });
});
