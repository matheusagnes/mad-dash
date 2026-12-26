// Measures what opening a dashboard costs, using only the public API, so the same
// script runs against any backend. Started by bench/run.sh; prints JSON.
//
// One "open" = GET the dashboard, then render its 12 widgets the way a browser does
// (six connections per host).
import http from 'node:http';
import { execFileSync } from 'node:child_process';

const base = new URL(process.env.BENCH_URL ?? 'http://127.0.0.1:18090');
const customer = { host: 'mad-dash-bench-customer', port: 5432, database: 'customer', username: 'reader', password: 'reader' };
const WIDGETS = 12;
const OPENS = 24; // 24 x 12 renders stays under the 300 renders/minute limit per person
const VIEWERS = Number(process.env.BENCH_VIEWERS ?? 20);

function client(token) {
  const agent = new http.Agent({ keepAlive: true, maxSockets: 6 });
  return (method, path, body) =>
    new Promise((resolve, reject) => {
      const payload = body === undefined ? undefined : JSON.stringify(body);
      const request = http.request(
        new URL(`/api/v1${path}`, base),
        {
          method,
          agent,
          headers: {
            accept: 'application/json',
            ...(token && { authorization: `Bearer ${token}` }),
            ...(payload && { 'content-type': 'application/json', 'content-length': Buffer.byteLength(payload) }),
          },
        },
        (response) => {
          const chunks = [];
          response.on('data', (chunk) => chunks.push(chunk));
          response.on('end', () => {
            const text = Buffer.concat(chunks).toString();
            if (response.statusCode >= 400) reject(new Error(`${method} ${path}: ${response.statusCode} ${text.slice(0, 300)}`));
            else resolve(text ? JSON.parse(text).data : null);
          });
        },
      );
      request.on('error', reject);
      request.end(payload);
    });
}

// A person with their own organization, connection, model and 12-widget dashboard.
async function person(index, table) {
  const { token } = await client()('POST', '/auth/register', {
    name: `Viewer ${index}`,
    email: `viewer-${index}@example.test`,
    password: 'bench-password-1',
    organizationName: `Bench ${index}`,
  });
  const api = client(token);
  const source = await api('POST', '/datasources', { name: 'Customer', engine: 'pgsql', ...customer });
  const model = await api('POST', '/datasets', {
    name: 'Orders',
    dataSourceUlid: source.ulid,
    definition: {
      primary: 'o',
      tables: [{ alias: 'o', name: table }],
      fields: ['status', 'country', 'channel'].map((name) => ({ name, table: 'o', column: name, type: 'string' })).concat(
        { name: 'ordered_at', table: 'o', column: 'ordered_at', type: 'date' },
        { name: 'total', table: 'o', column: 'total', type: 'number' },
      ),
      metrics: [
        { name: 'revenue', agg: 'sum', field: 'total' },
        { name: 'orders', agg: 'count', field: '*' },
      ],
    },
  });
  const widgets = [];
  for (let i = 0; i < WIDGETS; i++) {
    const field = ['status', 'country', 'channel'][i % 3];
    const paid = i % 4 === 0;
    const body =
      i % 2 === 0
        ? {
            kind: 'model',
            datasetUlid: model.ulid,
            spec: {
              query: {
                dimensions: i % 6 === 0 ? [{ field: 'ordered_at', bucket: 'month' }] : [{ field }],
                metrics: ['revenue', 'orders'],
                ...(paid && { filters: [{ field: 'status', op: '=', value: 'paid' }] }),
              },
              display: { type: 'table' },
            },
          }
        : {
            kind: 'sql',
            dataSourceUlid: source.ulid,
            spec: { sql: `SELECT ${field}, sum(total) AS total FROM ${table} WHERE id % ${i + 2} = 0 GROUP BY ${field}`, params: [], display: { type: 'table' } },
          };
    widgets.push((await api('POST', '/widgets', { name: `Widget ${i}`, ...body })).ulid);
  }
  const dashboard = await api('POST', '/dashboards', { name: 'Bench' });
  await api('PATCH', `/dashboards/${dashboard.ulid}`, {
    layout: { tabs: [], items: widgets.map((widget, i) => ({ widget, x: (i % 3) * 4, y: Math.floor(i / 3) * 4, w: 4, h: 4 })) },
  });
  return { api, widgets, dashboard: dashboard.ulid };
}

async function open({ api, widgets, dashboard }, refresh) {
  const started = performance.now();
  await api('GET', `/dashboards/${dashboard}`);
  await Promise.all(widgets.map((ulid) => api('GET', `/widgets/${ulid}/render?dash=${dashboard}${refresh ? '&refresh=1' : ''}`)));
  return performance.now() - started;
}

function stats(samples) {
  const sorted = [...samples].sort((a, b) => a - b);
  const at = (q) => Math.round(sorted[Math.min(sorted.length - 1, Math.floor(q * sorted.length))] * 10) / 10;
  return { p50: at(0.5), p95: at(0.95), max: at(1), samples: sorted.length };
}

async function repeat(times, run) {
  await run(); // the first one warms connections and compiled code
  const samples = [];
  for (let i = 1; i < times; i++) samples.push(await run());
  return stats(samples);
}

const sessions = () =>
  Number(
    execFileSync('docker', ['exec', 'mad-dash-bench-customer', 'psql', '-U', 'postgres', '-d', 'customer', '-tAc',
      "SELECT sessions FROM pg_stat_database WHERE datname = 'customer'"]).toString(),
  );
const settle = () => new Promise((resolve) => setTimeout(resolve, 2500)); // PostgreSQL publishes statistics with a delay

const result = {};
const timed = async (run) => {
  const started = performance.now();
  await run();
  return performance.now() - started;
};

const small = await person('small', 'orders_small');
const large = await person('large', 'orders');
const cached = await person('cached', 'orders');

result.requestMs = {
  me: await repeat(50, () => timed(() => small.api('GET', '/auth/me'))),
  collections: await repeat(50, () => timed(() => small.api('GET', '/collections'))),
};

await settle();
const before = sessions();
result.openMs = { smallTable: await repeat(OPENS, () => open(small, true)) };
await settle();
result.customerConnectionsPerOpen = Math.round(((sessions() - before) / OPENS) * 10) / 10;
result.openMs.largeTable = await repeat(OPENS, () => open(large, true));
result.openMs.cached = await repeat(OPENS, () => open(cached, false));

const viewers = [];
for (let i = 0; i < VIEWERS; i++) viewers.push(await person(i, 'orders_small'));
const opens = 20;
const samples = [];
const elapsed = await timed(() =>
  Promise.all(
    viewers.map(async (viewer) => {
      for (let i = 0; i < opens; i++) samples.push(await open(viewer, true));
    }),
  ),
);
result.load = {
  viewers: VIEWERS,
  opens: samples.length,
  opensPerSecond: Math.round((samples.length / elapsed) * 10000) / 10,
  openMs: stats(samples),
};

console.log(JSON.stringify(result, null, 2));
process.exit(0);
