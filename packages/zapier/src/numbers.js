'use strict';

const { call } = require('./api');

const search = {
  key: 'numbers',
  noun: 'Numbers',
  display: {
    label: 'Read the Numbers of an Analysis',
    description: 'Takes what an analysis shows now, for who has the access of the key.',
  },
  operation: {
    inputFields: [{ key: 'analysis', label: 'Analysis', required: true, dynamic: 'analyses.id.name' }],
    perform: async (z, bundle) => {
      const { analysis } = bundle.inputData;
      const { data } = await call(z, bundle, 'GET', `/widgets/${encodeURIComponent(analysis)}/render`);

      return [{ id: analysis, ...data }];
    },
    sample: {
      id: '01jf0000000000000000000002',
      block: { type: 'kpi', value: 1200 },
      widget: { ulid: '01jf0000000000000000000002', name: 'Sales' },
    },
  },
};

module.exports = { search };
