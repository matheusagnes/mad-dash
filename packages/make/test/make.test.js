'use strict';

const assert = require('node:assert/strict');
const { readdirSync, readFileSync } = require('node:fs');
const { join } = require('node:path');
const { test } = require('node:test');
const description = require('../../../backend/openapi/openapi.json');

const root = join(__dirname, '..');
const read = (path) => JSON.parse(readFileSync(join(root, path), 'utf8'));
const files = readdirSync(root, { recursive: true }).filter((path) => path.endsWith('.json') && !path.startsWith('node_modules'));

test('every request is to a route of the public API, with its method', () => {
  const asked = files.flatMap((path) => {
    const content = read(path);

    return (Array.isArray(content) ? content : [content]).filter((one) => typeof one.url === 'string').map(({ url, method = 'GET' }) => [url, method]);
  });
  assert.equal(asked.length, 10);
  for (const [url, method] of asked) {
    const path = `/api/v1${url.replace('{{parameters.url}}/api/v1', '').replace(/\{\{[^}]+\}\}/g, '{ulid}')}`;
    assert.ok(description.paths[path]?.[method.toLowerCase()], `${method} ${path}`);
  }
});

test('the events are the ones of the API', () => {
  const { schema } = description.paths['/api/v1/webhooks'].post.requestBody.content['application/json'];
  const named = schema.$ref ? description.components.schemas[schema.$ref.split('/').at(-1)] : schema;
  const options = read('webhook/parameters.json')[0].options.map(({ value }) => value);
  assert.deepEqual(options.sort(), [...named.properties.events.items.enum].sort());
});

test('the key never goes to the log', () => {
  for (const path of ['base.json', 'connection/communication.json']) {
    assert.ok(read(path).log.sanitize.includes('request.headers.authorization'), path);
  }
});
