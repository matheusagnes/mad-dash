'use strict';

const { base, call } = require('./api');

const FORMATS = { pdf: 'PDF', xlsx: 'Excel', csv: 'CSV', html: 'HTML', json: 'JSON' };
const LANGUAGES = { en: 'English', es: 'Español', fr: 'Français', 'pt-BR': 'Português (Brasil)' };

const sleep = (ms) => new Promise((done) => setTimeout(done, ms));

/** Zapier gives each step 30 seconds. */
const waitFor = async (z, bundle, file, { patience = 20_000, every = 2_000 } = {}) => {
  const end = Date.now() + patience;
  while (file.status === 'waiting' || file.status === 'running') {
    if (Date.now() + every > end) return file;
    await sleep(every);
    ({ data: file } = await call(z, bundle, 'GET', `/exports/${encodeURIComponent(file.ulid)}`));
  }
  if (file.status !== 'ready') throw new z.errors.Error('The file could not be made.', file.error ?? 'failed', 422);

  return file;
};

/** Runs in the step that uses the file, so a large one has the time of two steps. */
const download = async (z, bundle) => {
  const path = `/exports/${encodeURIComponent(bundle.inputData.ulid)}`;
  const { data } = await call(z, bundle, 'GET', path);
  const file = await waitFor(z, bundle, data);
  if (file.status !== 'ready') throw new z.errors.ThrottledError('The file is still being made.', 60);
  const response = z.request({
    url: `${base(bundle)}${path}/file`,
    headers: { Authorization: `Bearer ${bundle.authData.key}` },
    raw: true,
  });

  return z.stashFile(response, undefined, `${file.name}.${file.format}`);
};

const make = async (z, bundle, options) => {
  const { what, dashboard, analysis, format, locale } = bundle.inputData;
  const isDashboard = what === 'dashboard';
  const path = isDashboard
    ? `/dashboards/${encodeURIComponent(dashboard)}/exports`
    : `/widgets/${encodeURIComponent(analysis)}/exports`;
  const body = isDashboard ? { locale } : { format, locale };
  const { data } = await call(z, bundle, 'POST', path, { body });
  const file = await waitFor(z, bundle, data, options);

  return {
    id: file.ulid,
    name: file.name,
    format: file.format,
    status: file.status,
    expiresAt: file.expiresAt,
    file: z.dehydrateFile(download, { ulid: file.ulid }),
  };
};

const fields = (z, bundle) =>
  bundle.inputData.what === 'analysis'
    ? [
        { key: 'analysis', label: 'Analysis', required: true, dynamic: 'analyses.id.name' },
        { key: 'format', label: 'Format', required: true, choices: FORMATS, default: 'pdf' },
      ]
    : [{ key: 'dashboard', label: 'Dashboard', required: true, dynamic: 'dashboards.id.name' }];

module.exports = {
  waitFor,
  download,
  create: {
    key: 'file',
    noun: 'File',
    display: {
      label: 'Make a File',
      description: 'Makes a file of an analysis, or a PDF of a whole dashboard, to send or keep somewhere.',
    },
    operation: {
      inputFields: [
        {
          key: 'what',
          label: 'What Goes in the File',
          required: true,
          choices: { dashboard: 'A dashboard, in PDF', analysis: 'An analysis or a report' },
          default: 'dashboard',
          altersDynamicFields: true,
        },
        fields,
        { key: 'locale', label: 'Language', required: false, choices: LANGUAGES },
      ],
      perform: (z, bundle) => make(z, bundle),
      sample: {
        id: '01jf0000000000000000000003',
        name: 'Sales',
        format: 'pdf',
        status: 'ready',
        expiresAt: '2026-12-27T12:00:00Z',
        file: 'SAMPLE FILE',
      },
    },
  },
  make,
};
