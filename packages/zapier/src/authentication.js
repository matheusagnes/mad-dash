'use strict';

const { call } = require('./api');

module.exports = {
  type: 'custom',
  test: async (z, bundle) => (await call(z, bundle, 'GET', '/organizations/current')).data,
  connectionLabel: '{{name}}',
  fields: [
    {
      key: 'url',
      label: 'Address of mad-dash',
      required: true,
      type: 'string',
      placeholder: 'https://analytics.example.com',
    },
    {
      key: 'key',
      label: 'API key',
      required: true,
      type: 'password',
      helpText: 'An administrator makes one in **Settings › API keys**.',
    },
  ],
};
