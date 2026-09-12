import { test } from 'node:test';
import assert from 'node:assert/strict';
import { mintCustomerToken } from './broker.mjs';

const config = { apiUrl: 'https://dash.example.test', apiToken: 'server-only-secret', dashboard: '01aaaaaaaaaaaaaaaaaaaaaaaa', parameter: 'customer' };
test('two authenticated customers receive distinct locked params and a server-selected dashboard', async () => {
  const sent = [];
  const fetcher = async (url, options) => { sent.push({ url, ...options, body: JSON.parse(options.body) }); return Response.json({ data: { token: `scoped-${sent.length}`, expiresIn: 300, internal: 'never return' } }); };
  for (const id of ['A', 'B']) {
    assert.deepEqual(await mintCustomerToken(config, { id, subject: `user-${id}` }, fetcher), { token: `scoped-${sent.length}`, expiresIn: 300 });
  }
  assert.deepEqual(sent.map((request) => request.body.params), [{ customer: 'A' }, { customer: 'B' }]);
  assert.ok(sent.every((request) => request.url.endsWith(`/${config.dashboard}/embed-token`) && request.redirect === 'error' && request.body.latest === false && request.body.allow.length === 0));
  assert.equal(sent[0].headers.Authorization, 'Bearer server-only-secret');
});
test('missing authentication and unsafe configuration do not call upstream', async () => {
  const fail = () => { throw new Error('Unexpected upstream request'); };
  await assert.rejects(mintCustomerToken(config, null, fail), /Authenticated customer/);
  await assert.rejects(mintCustomerToken({ ...config, dashboard: '../other' }, { id: 'A', subject: 'user' }, fail), /Invalid server configuration/);
});
test('upstream errors and malformed responses never expose credentials or diagnostic payloads', async () => {
  for (const response of [new Response('server-only-secret', { status: 403 }), Response.json({ data: { token: 'x' } })]) {
    await assert.rejects(mintCustomerToken(config, { id: 'A', subject: 'user' }, async () => response), (error) => !error.message.includes('server-only-secret'));
  }
});
