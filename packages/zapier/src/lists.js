'use strict';

const { call } = require('./api');

/** What fills a list of the action. Zapier asks for a page at a time, from zero. */
const list = (key, noun, path) => ({
  key,
  noun,
  display: { label: `List of ${noun}`, description: 'Fills a field.', hidden: true },
  operation: {
    canPaginate: true,
    perform: async (z, bundle) => {
      const { data } = await call(z, bundle, 'GET', path, {
        params: { perPage: 100, page: (bundle.meta?.page ?? 0) + 1 },
      });

      return data.map(({ ulid, name }) => ({ id: ulid, name }));
    },
    sample: { id: '01jf0000000000000000000002', name: 'Sales' },
  },
});

module.exports = {
  dashboards: list('dashboards', 'Dashboard', '/dashboards'),
  analyses: list('analyses', 'Analysis', '/widgets'),
};
