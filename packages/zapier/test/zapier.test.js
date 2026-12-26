'use strict';

const assert = require('node:assert/strict');
const { createHmac } = require('node:crypto');
const { test } = require('node:test');
const { base } = require('../src/api');
const authentication = require('../src/authentication');
const { EVENTS, trigger } = require('../src/event');
const file = require('../src/file');
const lists = require('../src/lists');
const { search } = require('../src/numbers');
const description = require('../../../backend/openapi/openapi.json');

const routes = Object.entries(description.paths).map(([path, methods]) => [
  new RegExp(`^https://bi\\.example\\.com${path.replace(/\{\w+\}/g, '[^/]+')}$`),
  methods,
]);

/** The API has to have what is asked for: a wrong address would only fail in the account of somebody. */
const mustExist = ({ method = 'GET', url }) =>
  assert.ok(
    routes.some(([pattern, methods]) => pattern.test(url) && methods[method.toLowerCase()]),
    `${method} ${url}`,
  );

class Failure extends Error {
  constructor(message, code, status) {
    super(message);
    Object.assign(this, { code, status });
  }
}

/** What Zapier gives to each function, with answers in the place of a server. */
const zapier = (...answers) => {
  const asked = [];

  return {
    asked,
    request: async (options) => {
      mustExist(options);
      asked.push(options);
      const { status = 200, data } = answers.shift();

      return { status, data, getHeader: () => undefined };
    },
    dehydrateFile: (_, input) => `hydrate:${input.ulid}`,
    stashFile: async (response, _, name) => ((await response).status === 200 ? name : 'nothing'),
    errors: { Error: Failure, HaltedError: Failure, RefreshAuthError: Failure, ThrottledError: Failure },
  };
};

const authData = { url: 'https://bi.example.com/', key: 'secret-key' };

test('the events are the ones of the API', () => {
  const { schema } = description.paths['/api/v1/webhooks'].post.requestBody.content['application/json'];
  const named = schema.$ref ? description.components.schemas[schema.$ref.split('/').at(-1)] : schema;
  const { items } = named.properties.events;
  assert.deepEqual(Object.keys(EVENTS).sort(), [...items.enum].sort());
});

test('a key never leaves without https', () => {
  assert.equal(base({ authData }), 'https://bi.example.com/api/v1');
  assert.throws(() => base({ authData: { url: 'http://bi.example.com' } }));
});

test('the connection is tested, and has the name of the organization', async () => {
  const z = zapier({ data: { data: { name: 'Acme' } } });
  assert.deepEqual(await authentication.test(z, { authData }), { name: 'Acme' });
});

test('a Zap makes its webhook, and takes it away', async () => {
  const z = zapier({ status: 201, data: { data: { ulid: '01w', secret: 'shh' } } }, { status: 404, data: { error: {} } });
  const { performSubscribe, performUnsubscribe } = trigger.operation;
  const bundle = { authData, targetUrl: 'https://hooks.example.com/1', inputData: { events: ['file.ready'] } };
  assert.deepEqual(await performSubscribe(z, bundle), { ulid: '01w', secret: 'shh' });
  assert.deepEqual(z.asked[0].body, { name: 'Zapier', url: 'https://hooks.example.com/1', events: ['file.ready'] });
  assert.equal(z.asked[0].headers.Authorization, 'Bearer secret-key');
  await performUnsubscribe(z, { authData, subscribeData: { ulid: '01w' } });
  assert.equal(z.asked[1].url, 'https://bi.example.com/api/v1/webhooks/01w');
  assert.equal(z.asked[1].method, 'DELETE');
});

test('only what mad-dash signed starts a Zap', () => {
  const content = '{"event":"file.ready"}';
  const signature = (secret) => `sha256=${createHmac('sha256', secret).update(content).digest('hex')}`;
  const perform = (value) =>
    trigger.operation.perform(zapier(), {
      subscribeData: { secret: 'shh' },
      cleanedRequest: { event: 'file.ready' },
      rawRequest: { content, headers: { 'Http-X-Maddash-Signature': value } },
    });
  assert.deepEqual(perform(signature('shh')), [{ event: 'file.ready' }]);
  assert.deepEqual(perform(`${signature('old')}, ${signature('shh')}`), [{ event: 'file.ready' }]);
  for (const wrong of [signature('other'), 'sha256=', undefined]) assert.throws(() => perform(wrong), /not signed/);
});

test('a file of a dashboard and of an analysis', async () => {
  const ready = { ulid: '01f', name: 'Sales', format: 'pdf', status: 'ready' };
  const z = zapier({ status: 202, data: { data: ready } }, { status: 202, data: { data: ready } });
  const made = await file.make(z, { authData, inputData: { what: 'dashboard', dashboard: '01d', locale: 'fr' } });
  assert.equal(made.file, 'hydrate:01f');
  assert.equal(z.asked[0].url, 'https://bi.example.com/api/v1/dashboards/01d/exports');
  assert.deepEqual(z.asked[0].body, { locale: 'fr' });
  await file.make(z, { authData, inputData: { what: 'analysis', analysis: '../x', format: 'xlsx' } });
  assert.equal(z.asked[1].url, 'https://bi.example.com/api/v1/widgets/..%2Fx/exports');
});

test('the numbers of an analysis', async () => {
  const block = { type: 'kpi', value: 42 };
  const z = zapier({ data: { data: { block, widget: { ulid: '01a', name: 'Sales' } } } });
  const [found] = await search.operation.perform(z, { authData, inputData: { analysis: '01a' } });
  assert.deepEqual(found, { id: '01a', block, widget: { ulid: '01a', name: 'Sales' } });
  assert.equal(z.asked[0].url, 'https://bi.example.com/api/v1/widgets/01a/render');
});

test('a file that takes long, and one that cannot be made', async () => {
  const running = { data: { data: { ulid: '01f', status: 'running' } } };
  const options = { patience: 5, every: 1 };
  const slow = await file.waitFor(zapier(...Array(20).fill(running)), { authData }, running.data.data, options);
  assert.equal(slow.status, 'running');
  const failed = { data: { data: { ulid: '01f', status: 'failed', error: 'too_large' } } };
  await assert.rejects(file.waitFor(zapier(failed), { authData }, running.data.data, options), { code: 'too_large' });
  const ready = { data: { data: { ulid: '01f', status: 'ready', name: 'Sales', format: 'pdf' } } };
  assert.equal(await file.download(zapier(ready, {}), { authData, inputData: { ulid: '01f' } }), 'Sales.pdf');
});

test('lists come by pages, and an error says what the server said', async () => {
  const z = zapier({ data: { data: [{ ulid: '01d', name: 'Sales', other: 1 }] } }, { status: 403, data: { error: { code: 'auth.forbidden', message: 'No.' } } });
  const { perform } = lists.dashboards.operation;
  assert.deepEqual(await perform(z, { authData, meta: { page: 1 } }), [{ id: '01d', name: 'Sales' }]);
  assert.equal(z.asked[0].params.page, 2);
  await assert.rejects(perform(z, { authData }), { message: 'No.', code: 'auth.forbidden', status: 403 });
});
