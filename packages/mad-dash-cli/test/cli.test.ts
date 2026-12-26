import { createServer, type IncomingMessage, type Server } from 'node:http';
import { mkdir, mkdtemp, readdir, readFile, rm, stat, symlink, writeFile } from 'node:fs/promises';
import type { AddressInfo } from 'node:net';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { run } from '../src/commands';
import { access, addressOf, save } from '../src/config';
import { shown, writeFiles } from '../src/files';

let folder: string;
let server: Server;
let asked: { method: string; path: string; headers: IncomingMessage['headers']; body: unknown }[];
let answers: Record<string, { status?: number; body: unknown; headers?: Record<string, string> }[]>;
let out: string;

beforeEach(async () => {
  folder = await mkdtemp(join(tmpdir(), 'mad-dash-cli-'));
  asked = [];
  answers = {};
  out = '';
  server = createServer((request, response) => {
    let text = '';
    request.on('data', (chunk) => (text += chunk));
    request.on('end', () => {
      const path = request.url!;
      asked.push({
        method: request.method!,
        path,
        headers: request.headers,
        body: text === '' ? undefined : JSON.parse(text),
      });
      const list = answers[`${request.method} ${path}`] ?? [];
      const answer = list.length > 1 ? list.shift()! : list[0];
      response.writeHead(answer?.status ?? (answer === undefined ? 404 : 200), answer?.headers);
      response.end(
        typeof answer?.body === 'string' ? answer.body : JSON.stringify(answer?.body ?? { error: {} }),
      );
    });
  });
  await new Promise<void>((done) => server.listen(0, '127.0.0.1', done));
  vi.stubEnv('XDG_CONFIG_HOME', join(folder, 'config'));
  vi.stubEnv('MAD_DASH_URL', `http://127.0.0.1:${(server.address() as AddressInfo).port}`);
  vi.stubEnv('MAD_DASH_API_KEY', 'mdkey_test');
  vi.spyOn(process.stdout, 'write').mockImplementation((text) => {
    out += String(text);
    return true;
  });
  vi.spyOn(process.stderr, 'write').mockImplementation(() => true);
});

afterEach(async () => {
  vi.restoreAllMocks();
  vi.unstubAllEnvs();
  await new Promise((done) => server.close(done));
  await rm(folder, { recursive: true, force: true });
});

const plan = (more: object = {}) => ({
  data: {
    entries: [{ kind: 'cards', key: 'revenue', status: 'updated', changes: ['spec'] }],
    warnings: null,
    counts: { updated: 1 },
    canApply: true,
    published: 0,
    review: 'r1',
    ...more,
  },
});

it('writes what the server has, and only what is different', async () => {
  const files = { 'cards/revenue.yaml': 'version: 1\n', 'dashboards/sales.yaml': 'version: 1\n' };
  answers['GET /api/v1/content-code/files'] = [{ body: { data: { files, unreadable: [] } } }];
  const into = join(folder, 'content');
  await run(['export', into]);
  expect(await readFile(join(into, 'cards/revenue.yaml'), 'utf8')).toBe('version: 1\n');
  expect(asked[0]!.headers.authorization).toBe('Bearer mdkey_test');
  expect(asked[0]!.headers['x-md-command']).toBe('export');

  out = '';
  await run(['export', into, '--json']);
  expect(JSON.parse(out).written).toEqual([]);
});

it('never writes outside of the folder', async () => {
  for (const name of [
    '../out.yaml',
    'cards/../../out.yaml',
    '/tmp/out.yaml',
    'cards/run.sh',
    'hooks/a.yaml',
    '.env.yaml',
    'cards\\..\\..\\out.yaml',
  ]) {
    await expect(writeFiles(join(folder, 'content'), { [name]: 'x' }), name).rejects.toThrow(/strange name/);
  }
  await mkdir(join(folder, 'content/cards'), { recursive: true });
  await writeFile(join(folder, 'mine.yaml'), 'mine');
  await symlink(join(folder, 'mine.yaml'), join(folder, 'content/cards/a.yaml'));
  await expect(writeFiles(join(folder, 'content'), { 'cards/a.yaml': 'x' })).rejects.toThrow(/not a file/);
  expect(await readFile(join(folder, 'mine.yaml'), 'utf8')).toBe('mine');
});

it('sends only the files of the content, and applies what was planned', async () => {
  await mkdir(join(folder, 'cards'));
  await writeFile(join(folder, 'cards/revenue.yaml'), 'version: 1\n');
  await writeFile(join(folder, 'README.md'), 'no');
  await writeFile(join(folder, '.env'), 'SECRET=1');
  answers['POST /api/v1/content-code/plan'] = [{ body: plan() }];
  answers['POST /api/v1/content-code/import'] = [{ body: plan({ published: 1 }) }];

  await run(['plan', folder]);
  expect(asked).toHaveLength(1);
  expect(asked[0]!.body).toEqual({ files: { 'cards/revenue.yaml': 'version: 1\n' }, prune: false });
  expect(out).toContain('~ cards/revenue  spec');

  await run(['import', folder, '--publish', '--yes']);
  expect(asked.at(-1)!.body).toMatchObject({ review: 'r1', publish: true, prune: false });
});

it('writes nothing when a file is wrong, or when nobody can answer', async () => {
  await writeFile(join(folder, 'a.yaml'), 'version: 1\n');
  answers['POST /api/v1/content-code/plan'] = [
    { body: plan({ canApply: false }) },
    { body: plan() },
  ];
  await expect(run(['import', folder, '--yes'])).rejects.toThrow(/Some files are wrong/);
  await expect(run(['import', folder])).rejects.toThrow(/--yes/);
  expect(asked.map((one) => one.path)).not.toContain('/api/v1/content-code/import');
});

it('applies the commit that was planned', async () => {
  answers['POST /api/v1/content-code/repository/plan'] = [{ body: plan({ commit: 'c1' }) }];
  answers['POST /api/v1/content-code/repository/import'] = [{ body: plan() }];
  await run(['pull', '--yes']);
  expect(asked.at(-1)!.body).toMatchObject({ commit: 'c1', review: 'r1' });
});

it('waits for a report and saves it', async () => {
  answers['POST /api/v1/widgets/W1/exports'] = [{ status: 202, body: { data: { ulid: 'E1' } } }];
  answers['GET /api/v1/exports/E1'] = [
    { body: { data: { status: 'running' } } },
    { body: { data: { status: 'ready' } } },
  ];
  answers['GET /api/v1/exports/E1/file'] = [{ body: 'a,b\n' }];
  const file = join(folder, 'revenue.csv');
  await run(['report', 'card', 'W1', '--format', 'csv', '--param', 'region=north=1', '--out', file]);
  expect(asked[0]!.body).toEqual({ locale: 'en', format: 'csv', params: { region: 'north=1' } });
  expect(await readFile(file, 'utf8')).toBe('a,b\n');

  await expect(run(['report', 'dashboard', 'D1', '--format', 'csv'])).rejects.toThrow(/always a PDF/);
  answers['GET /api/v1/exports/E1'] = [{ body: { data: { status: 'failed' } } }];
  await expect(run(['report', 'card', 'W1'])).rejects.toThrow(/could not be made/);
});

it('says what the server refused, and takes the key nowhere else', async () => {
  answers['GET /api/v1/dashboards'] = [
    { status: 403, body: { error: { code: 'auth.forbidden', message: 'No.', details: { scope: 'dashboards:read' } } } },
    { status: 302, body: '', headers: { location: 'http://127.0.0.1:1/' } },
  ];
  await expect(run(['api', 'get', '/api/v1/dashboards'])).rejects.toMatchObject({ code: 'auth.forbidden', status: 403 });
  await expect(run(['api', 'get', '/dashboards'])).rejects.toThrow(/did not answer/);
});

it('keeps the key where only the person reads it, and only for its server', async () => {
  vi.stubEnv('MAD_DASH_URL', undefined);
  vi.stubEnv('MAD_DASH_API_KEY', undefined);
  await expect(access()).rejects.toThrow(/login/);
  const file = await save({ url: 'https://a.example.com', key: 'mdkey_a' });
  if (process.platform !== 'win32') expect((await stat(file)).mode & 0o777).toBe(0o600);
  expect(await access()).toEqual({ url: 'https://a.example.com', key: 'mdkey_a' });
  vi.stubEnv('MAD_DASH_URL', 'https://b.example.com');
  await expect(access()).rejects.toThrow(/login/);
});

it('reads addresses and hides what a terminal would obey', () => {
  expect(addressOf('https://a.example.com/bi/?x=1')).toBe('https://a.example.com/bi');
  expect(() => addressOf('file:///etc/passwd')).toThrow();
  expect(() => addressOf('https://me:secret@a.example.com')).toThrow();
  expect(shown('a\u001b[2Jb')).toBe('a [2Jb');
});

it('writes a guide, and leaves the one of somebody alone', async () => {
  await writeFile(join(folder, 'AGENTS.md'), 'mine');
  await run(['init', folder]);
  expect(await readFile(join(folder, 'AGENTS.md'), 'utf8')).toBe('mine');
  expect(await readdir(join(folder, '.github/workflows'))).toEqual(['mad-dash.yml']);
});
