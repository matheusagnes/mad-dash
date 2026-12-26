'use strict';

const { call } = require('./api');

const sleep = (ms) => new Promise((done) => setTimeout(done, ms));

const search = (path) =>
  async function (filter, paginationToken) {
    const page = Number(paginationToken ?? 1);
    const { data, meta } = await call(this, 'GET', path, {
      qs: { perPage: 100, page, ...(filter ? { search: filter } : {}) },
    });

    return {
      results: data.map(({ ulid, name }) => ({ name, value: ulid })),
      paginationToken: meta.page * meta.perPage < meta.total ? String(page + 1) : undefined,
    };
  };

const chosen = (displayName, name, what, method) => ({
  displayName,
  name,
  type: 'resourceLocator',
  default: { mode: 'list', value: '' },
  required: true,
  displayOptions: { show: { what: [what] } },
  modes: [
    { displayName: 'From List', name: 'list', type: 'list', typeOptions: { searchListMethod: method, searchable: true } },
    { displayName: 'By ID', name: 'id', type: 'string' },
  ],
});

class MadDash {
  description = {
    displayName: 'mad-dash',
    name: 'madDash',
    icon: 'file:madDash.svg',
    group: ['output'],
    version: 1,
    subtitle: 'Make a file',
    description: 'Makes a file of an analysis, or a PDF of a whole dashboard',
    defaults: { name: 'mad-dash' },
    inputs: ['main'],
    outputs: ['main'],
    credentials: [{ name: 'madDashApi', required: true }],
    properties: [
      {
        displayName: 'What Goes in the File',
        name: 'what',
        type: 'options',
        noDataExpression: true,
        default: 'dashboard',
        options: [
          { name: 'Dashboard, in PDF', value: 'dashboard' },
          { name: 'Analysis or Report', value: 'analysis' },
        ],
      },
      chosen('Dashboard', 'dashboard', 'dashboard', 'dashboards'),
      chosen('Analysis', 'analysis', 'analysis', 'analyses'),
      {
        displayName: 'Format',
        name: 'format',
        type: 'options',
        default: 'pdf',
        displayOptions: { show: { what: ['analysis'] } },
        options: ['pdf', 'xlsx', 'csv', 'html', 'json'].map((value) => ({ name: value.toUpperCase(), value })),
      },
      {
        displayName: 'Language',
        name: 'locale',
        type: 'options',
        default: 'en',
        options: [
          { name: 'English', value: 'en' },
          { name: 'Español', value: 'es' },
          { name: 'Français', value: 'fr' },
          { name: 'Português (Brasil)', value: 'pt-BR' },
        ],
      },
      {
        displayName: 'Put Output File in Field',
        name: 'field',
        type: 'string',
        default: 'data',
        required: true,
      },
      {
        displayName: 'Wait for (Minutes)',
        name: 'minutes',
        type: 'number',
        typeOptions: { minValue: 1, maxValue: 60 },
        default: 5,
        description: 'A large file is made in the queue of mad-dash',
      },
    ],
  };

  methods = { listSearch: { dashboards: search('/dashboards'), analyses: search('/widgets') } };

  /** How long to rest between two questions. */
  static every = 2000;

  async execute() {
    const items = this.getInputData();
    const made = [];
    for (let i = 0; i < items.length; i++) {
      try {
        made.push(await makeFile(this, i));
      } catch (error) {
        if (!this.continueOnFail()) throw error;
        made.push({ json: { error: error.message }, pairedItem: i });
      }
    }

    return [made];
  }
}

async function makeFile(node, i) {
  const what = node.getNodeParameter('what', i);
  const ulid = encodeURIComponent(node.getNodeParameter(what, i, '', { extractValue: true }));
  const locale = node.getNodeParameter('locale', i);
  let { data: file } =
    what === 'dashboard'
      ? await call(node, 'POST', `/dashboards/${ulid}/exports`, { body: { locale } })
      : await call(node, 'POST', `/widgets/${ulid}/exports`, {
          body: { locale, format: node.getNodeParameter('format', i) },
        });

  const path = `/exports/${encodeURIComponent(file.ulid)}`;
  const end = Date.now() + node.getNodeParameter('minutes', i) * 60_000;
  while (file.status === 'waiting' || file.status === 'running') {
    if (Date.now() > end) throw new Error('The file is still being made. Wait for more minutes.');
    await sleep(MadDash.every);
    ({ data: file } = await call(node, 'GET', path));
  }
  if (file.status !== 'ready') throw new Error(`The file could not be made: ${file.error ?? 'failed'}`);

  const content = await call(node, 'GET', `${path}/file`, { json: false, encoding: 'arraybuffer' });
  const binary = await node.helpers.prepareBinaryData(Buffer.from(content), `${file.name}.${file.format}`);

  return { json: file, binary: { [node.getNodeParameter('field', i)]: binary }, pairedItem: i };
}

module.exports = { MadDash };
