'use strict';

const assert = require('node:assert/strict');
const { createHmac } = require('node:crypto');
const { existsSync } = require('node:fs');
const { join } = require('node:path');
const { test } = require('node:test');
const { EVENTS } = require('../nodes/MadDash/api');
const { MadDashApi } = require('../credentials/MadDashApi.credentials');
const { MadDash } = require('../nodes/MadDash/MadDash.node');
const { MadDashTrigger } = require('../nodes/MadDash/MadDashTrigger.node');
const description = require('../../../backend/openapi/openapi.json');
const { n8n } = require('../package.json');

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

/** What n8n gives to a node, with answers in the place of a server. */
const node = ({ parameters = {}, kept = {}, answers = [], request = {}, ...more } = {}) => {
  const asked = [];

  return {
    asked,
    kept,
    getCredentials: async () => ({ url: 'https://bi.example.com/', key: 'secret-key' }),
    getWorkflowStaticData: () => kept,
    getWorkflow: () => ({ name: 'Sales' }),
    getNodeWebhookUrl: () => 'https://n8n.example.com/webhook/1',
    getNodeParameter: (name) => parameters[name],
    getInputData: () => [{ json: {} }],
    continueOnFail: () => false,
    getRequestObject: () => request,
    getHeaderData: () => request.headers ?? {},
    getBodyData: () => JSON.parse(request.rawBody),
    helpers: {
      httpRequestWithAuthentication: async (_, options) => {
        mustExist(options);
        asked.push(options);
        const answer = answers.shift();
        if (answer instanceof Error) throw answer;

        return answer;
      },
      returnJsonArray: (one) => [{ json: one }],
      prepareBinaryData: async (content, name) => ({ content: content.toString(), name }),
    },
    ...more,
  };
};

const missing = () => Object.assign(new Error('Not found'), { httpCode: '404' });

test('n8n finds each file and the class with its name', () => {
  for (const path of [...n8n.credentials, ...n8n.nodes]) {
    const name = path.split('/').at(-1).split('.')[0];
    const made = new (require(join('..', path))[name])();
    const icon = made.icon ?? made.description.icon;
    assert.ok(existsSync(join(__dirname, '..', path, '..', icon.replace('file:', ''))), icon);
  }
});

test('the events are the ones of the API', () => {
  const { schema } = description.paths['/api/v1/webhooks'].post.requestBody.content['application/json'];
  const named = schema.$ref ? description.components.schemas[schema.$ref.split('/').at(-1)] : schema;
  assert.deepEqual(Object.keys(EVENTS).sort(), [...named.properties.events.items.enum].sort());
});

test('the connection is tested with a route of the API', () => {
  mustExist({ url: `https://bi.example.com${new MadDashApi().test.request.url}` });
});

test('a workflow makes its webhook, knows it and takes it away', async () => {
  const { checkExists, create, delete: remove } = new MadDashTrigger().webhookMethods.default;
  const it = node({
    parameters: { events: ['alert.triggered'] },
    answers: [{ data: { ulid: '01w', secret: 'shh' } }, { data: { enabled: true } }, { data: { enabled: false } }, {}, missing()],
  });
  assert.equal(await checkExists.call(it), false);
  assert.equal(await create.call(it), true);
  assert.deepEqual(it.kept, { ulid: '01w', secret: 'shh' });
  assert.deepEqual(it.asked[0].body, { name: 'n8n: Sales', url: 'https://n8n.example.com/webhook/1', events: ['alert.triggered'] });
  assert.equal(it.asked[0].url, 'https://bi.example.com/api/v1/webhooks');
  assert.equal(await checkExists.call(it), true);
  // Turned off on the other side: it is deleted, and made again by n8n.
  assert.equal(await checkExists.call(it), false);
  assert.equal(it.asked.at(-1).method, 'DELETE');
  assert.deepEqual(it.kept, {});
  it.kept.ulid = '01x';
  assert.equal(await remove.call(it), true);
  assert.deepEqual(it.kept, {});
});

test('only what mad-dash signed starts a workflow', async () => {
  const rawBody = Buffer.from('{"event":"file.ready"}');
  const signature = `sha256=${createHmac('sha256', 'shh').update(rawBody).digest('hex')}`;
  const receive = (header, kept) => {
    const answered = [];
    const response = { status: (code) => (answered.push(code), response), send: () => response, end: () => {} };
    const it = node({ kept, request: { rawBody, headers: { 'x-maddash-signature': header } }, getResponseObject: () => response });

    return new MadDashTrigger().webhook.call(it).then((result) => ({ result, answered }));
  };
  const right = await receive(signature, { secret: 'shh' });
  assert.deepEqual(right.result, { workflowData: [[{ json: { event: 'file.ready' } }]] });
  for (const [header, kept] of [[signature, { secret: 'other' }], [signature, {}], [undefined, { secret: 'shh' }]]) {
    const { result, answered } = await receive(header, kept);
    assert.deepEqual(result, { noWebhookResponse: true });
    assert.deepEqual(answered, [401]);
  }
});

test('a file is asked for, waited for and taken', async () => {
  MadDash.every = 1;
  const file = { ulid: '01f', name: 'Sales', format: 'xlsx' };
  const it = node({
    parameters: { what: 'analysis', analysis: '01a', format: 'xlsx', locale: 'en', field: 'data', minutes: 1 },
    answers: [{ data: { ...file, status: 'waiting' } }, { data: { ...file, status: 'ready' } }, Buffer.from('rows')],
  });
  const [[made]] = await new MadDash().execute.call(it);
  assert.deepEqual(made.binary.data, { content: 'rows', name: 'Sales.xlsx' });
  assert.deepEqual(it.asked[0].body, { locale: 'en', format: 'xlsx' });
  assert.deepEqual(
    it.asked.map(({ url }) => url.replace('https://bi.example.com/api/v1', '')),
    ['/widgets/01a/exports', '/exports/01f', '/exports/01f/file'],
  );
  const failed = node({ parameters: { what: 'dashboard', dashboard: '01d', minutes: 1 }, answers: [{ data: { ...file, status: 'failed' } }] });
  await assert.rejects(new MadDash().execute.call(failed), /could not be made/);
});

test('the numbers of an analysis', async () => {
  const data = { block: { type: 'kpi', value: 42 }, widget: { ulid: '01a', name: 'Sales' } };
  const it = node({ parameters: { operation: 'read', analysis: '01a' }, answers: [{ data }] });
  assert.deepEqual(await new MadDash().execute.call(it), [[{ json: data, pairedItem: 0 }]]);
  assert.equal(it.asked[0].url, 'https://bi.example.com/api/v1/widgets/01a/render');
});

test('the lists come by pages', async () => {
  const it = node({ answers: [{ data: [{ ulid: '01d', name: 'Sales' }], meta: { page: 1, perPage: 100, total: 101 } }] });
  const found = await new MadDash().methods.listSearch.dashboards.call(it, 'sal');
  assert.deepEqual(found, { results: [{ name: 'Sales', value: '01d' }], paginationToken: '2' });
  assert.deepEqual(it.asked[0].qs, { perPage: 100, page: 1, search: 'sal' });
});
