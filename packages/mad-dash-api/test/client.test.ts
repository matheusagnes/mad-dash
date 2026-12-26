import { expect, it } from 'vitest';
import { createClient } from '../src';

it('sends the key, and throws what the server says is wrong', async () => {
  const asked: Request[] = [];
  const client = createClient({
    url: 'https://analytics.example.com/',
    key: 'mdkey_test',
    fetch: async (request) => {
      asked.push(request);
      return Response.json(
        { error: { code: 'auth.forbidden', message: 'No.', details: { scope: 'dashboards:read' } } },
        { status: 403 },
      );
    },
  });
  await expect(client.GET('/api/v1/dashboards')).rejects.toMatchObject({
    status: 403,
    code: 'auth.forbidden',
    details: { scope: 'dashboards:read' },
  });
  expect(asked[0]?.url).toBe('https://analytics.example.com/api/v1/dashboards');
  expect(asked[0]?.headers.get('authorization')).toBe('Bearer mdkey_test');
});
