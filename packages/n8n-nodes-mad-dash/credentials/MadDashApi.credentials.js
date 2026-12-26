'use strict';

class MadDashApi {
  name = 'madDashApi';
  displayName = 'mad-dash API';
  icon = 'file:madDash.svg';
  documentationUrl = 'https://github.com/matheusagnes/mad-dash/blob/main/docs/automation.md';
  properties = [
    {
      displayName: 'Address',
      name: 'url',
      type: 'string',
      default: '',
      placeholder: 'https://analytics.example.com',
      required: true,
    },
    {
      displayName: 'API Key',
      name: 'key',
      type: 'string',
      typeOptions: { password: true },
      default: '',
      required: true,
      description: 'An administrator makes one in Settings › API keys',
    },
  ];
  authenticate = {
    type: 'generic',
    properties: { headers: { Authorization: '=Bearer {{$credentials.key}}' } },
  };
  test = {
    request: {
      baseURL: '={{$credentials.url.replace(/\\/+$/, "")}}',
      url: '/api/v1/organizations/current',
    },
  };
}

module.exports = { MadDashApi };
