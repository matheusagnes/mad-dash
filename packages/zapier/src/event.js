'use strict';

const { createHmac, timingSafeEqual } = require('node:crypto');
const { call } = require('./api');

const EVENTS = {
  'alert.triggered': 'An alert went off',
  'subscription.sent': 'A report was sent',
  'file.ready': 'A file is ready',
  'file.failed': 'A file could not be made',
  'file.downloaded': 'Somebody took a file',
  'dashboard.created': 'A dashboard was made',
  'dashboard.published': 'A dashboard was published',
  'dashboard.viewed': 'Somebody saw a dashboard',
  'dashboard.deleted': 'A dashboard was deleted',
  'dashboard.link_opened': 'A public link was opened',
  'dashboard.link_closed': 'A public link was closed',
  'member.added': 'A person joined',
  'member.removed': 'A person left',
  'account.connected': 'An account of another service was connected',
  'post.created': 'A post was made',
  'post.changed': 'A post was changed',
  'post.approved': 'A post was approved',
  'post.scheduled': 'A person confirmed that a post goes out',
  'post.published': 'A post was published',
  'post.failed': 'A post did not go out, or nobody knows',
  'post.deleted': 'A post was deleted',
};

const sample = {
  id: '01jg0000000000000000000000',
  event: 'dashboard.published',
  createdAt: '2026-12-26T12:00:00Z',
  organization: { ulid: '01jf0000000000000000000000', name: 'Acme' },
  by: { kind: 'person', ulid: '01jf0000000000000000000001', name: 'Ana' },
  subject: {
    kind: 'dashboard',
    ulid: '01jf0000000000000000000002',
    name: 'Sales',
    url: 'https://analytics.example.com/dashboards/01jf0000000000000000000002',
  },
  customer: null,
  details: { version: 3 },
};

/** Two signatures come for a day after the secret is changed, and one of them is right. */
const isSigned = (body, header, secret) => {
  const right = Buffer.from(`sha256=${createHmac('sha256', secret).update(body).digest('hex')}`);

  return String(header ?? '')
    .split(', ')
    .some((one) => {
      const given = Buffer.from(one);

      return given.length === right.length && timingSafeEqual(given, right);
    });
};

const headerOf = (headers, name) =>
  Object.entries(headers ?? {}).find(([key]) => key.toLowerCase().replace(/^http-/, '') === name)?.[1];

const subscribe = async (z, bundle) => {
  const { data } = await call(z, bundle, 'POST', '/webhooks', {
    body: { name: 'Zapier', url: bundle.targetUrl, events: bundle.inputData.events },
  });

  return { ulid: data.ulid, secret: data.secret };
};

const unsubscribe = async (z, bundle) => {
  try {
    await call(z, bundle, 'DELETE', `/webhooks/${encodeURIComponent(bundle.subscribeData.ulid)}`);
  } catch (error) {
    // Somebody already deleted it.
    if (error.status !== 404) throw error;
  }

  return {};
};

const perform = (z, bundle) => {
  const { content, headers } = bundle.rawRequest ?? {};
  if (!isSigned(content ?? '', headerOf(headers, 'x-maddash-signature'), bundle.subscribeData.secret)) {
    throw new z.errors.HaltedError('This message was not signed by mad-dash.');
  }

  return [bundle.cleanedRequest];
};

module.exports = {
  EVENTS,
  isSigned,
  trigger: {
    key: 'event',
    noun: 'Event',
    display: {
      label: 'Something Happens',
      description: 'Triggers when an alert goes off, a report is sent, a file is ready, or a dashboard is published.',
    },
    operation: {
      type: 'hook',
      inputFields: [
        { key: 'events', label: 'Events', required: true, list: true, choices: EVENTS, type: 'string' },
      ],
      performSubscribe: subscribe,
      performUnsubscribe: unsubscribe,
      perform,
      // There is no list of what happened: people see an example while they build.
      performList: () => [sample],
      sample,
    },
  },
};
