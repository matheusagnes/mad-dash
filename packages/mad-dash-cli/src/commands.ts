import { existsSync } from 'node:fs';
import { mkdir, writeFile } from 'node:fs/promises';
import { dirname, join } from 'node:path';
import { createInterface } from 'node:readline/promises';
import { Writable } from 'node:stream';
import { parseArgs } from 'node:util';
import { Api, Problem, Refused, type Command } from './api';
import { access, addressOf, save } from './config';
import { readFiles, shown, writeFiles, type Files } from './files';
import { AGENTS, WORKFLOW } from './guide';

const HELP = `mad-dash: content as files, reports and the public API

  mad-dash login                      keep the address and the key of an installation
  mad-dash dashboards [--search TEXT] list the dashboards
  mad-dash export [DIR]               write the content as files
  mad-dash plan [DIR] [--prune]       show what the files would change, and write nothing
  mad-dash import [DIR]               apply the files
      --prune      move to the trash what no file has
      --publish    publish the dashboards whose files say that they are published
      --yes        do not ask
  mad-dash pull                       apply the last commit of the repository of the organization
      --prune --publish --yes         as above
  mad-dash propose -m TEXT            send the content to a new branch of the repository
      --branch NAME
  mad-dash report dashboard|card ULID make a file and save it
      --format pdf|xlsx|csv|html|ods|rtf|xls|json, of a card
      --param NAME=VALUE              the value of a filter, as many times as needed
      --out FILE
  mad-dash api METHOD PATH [JSON]     ask anything to the public API, such as: api GET /dashboards
  mad-dash init [DIR]                 write a guide for agents and an example for CI

DIR is the current folder without it. --json writes what the server answered.
MAD_DASH_URL and MAD_DASH_API_KEY come before what login kept.
`;

const options = {
  help: { type: 'boolean', short: 'h' },
  json: { type: 'boolean' },
  yes: { type: 'boolean', short: 'y' },
  prune: { type: 'boolean' },
  publish: { type: 'boolean' },
  search: { type: 'string' },
  message: { type: 'string', short: 'm' },
  branch: { type: 'string' },
  format: { type: 'string' },
  param: { type: 'string', multiple: true },
  locale: { type: 'string' },
  out: { type: 'string', short: 'o' },
} as const;

type Flags = ReturnType<typeof parseArgs<{ options: typeof options }>>['values'];

interface Entry {
  kind: string;
  key: string;
  status: string;
  file?: string;
  changes: string[] | null;
  error?: { message: string };
}

interface Plan {
  entries: Entry[];
  warnings: { message: string }[] | null;
  counts: Record<string, number>;
  canApply: boolean;
  published: number;
  review: string;
  commit?: string;
}

const say = (text: string): void => void process.stdout.write(`${text}\n`);
const tell = (text: string): void => void process.stderr.write(`${text}\n`);

function showPlan(plan: Plan): void {
  const signs: Record<string, string> = { created: '+', updated: '~', removed: '-', conflict: '!' };
  for (const entry of plan.entries) {
    const sign = signs[entry.status];
    if (sign === undefined) continue;
    const about = entry.error?.message ?? (entry.changes ?? []).join(', ');
    say(shown(`${sign} ${entry.kind}/${entry.key}${about === '' ? '' : `  ${about}`}`));
  }
  for (const warning of plan.warnings ?? []) tell(shown(`warning: ${warning.message}`));
  const { created = 0, updated = 0, removed = 0, conflict = 0, unchanged = 0 } = plan.counts;
  say(
    `${created} to create, ${updated} to change, ${removed} to the trash, ${unchanged} the same, ${conflict} wrong.`,
  );
}

const changesOf = (plan: Plan) =>
  (plan.counts.created ?? 0) + (plan.counts.updated ?? 0) + (plan.counts.removed ?? 0);

async function sure(question: string, flags: Flags): Promise<boolean> {
  if (flags.yes) return true;
  if (!process.stdin.isTTY) throw new Problem('Nobody is here to answer. Use --yes to apply without asking.');
  const reader = createInterface({ input: process.stdin, output: process.stderr });
  try {
    return /^y(es)?$/i.test((await reader.question(`${question} [y/N] `)).trim());
  } finally {
    reader.close();
  }
}

/** Reads a line without showing it. */
async function hidden(question: string): Promise<string> {
  const muted = new Writable({ write: (_chunk, _encoding, done) => done() });
  const reader = createInterface({ input: process.stdin, output: muted, terminal: true });
  process.stderr.write(question);
  try {
    return (await reader.question('')).trim();
  } finally {
    reader.close();
    process.stderr.write('\n');
  }
}

async function login(): Promise<void> {
  if (!process.stdin.isTTY) {
    throw new Problem('login asks a person. In a pipeline, set MAD_DASH_URL and MAD_DASH_API_KEY.');
  }
  const reader = createInterface({ input: process.stdin, output: process.stderr });
  const url = addressOf((await reader.question('Address of mad-dash: ')).trim());
  reader.close();
  if (url.startsWith('http:') && !['localhost', '127.0.0.1', '[::1]'].includes(new URL(url).hostname)) {
    tell('warning: without https, who is in the way can read the key.');
  }
  const key = await hidden('API key (it is not shown): ');
  if (!key.startsWith('mdkey_')) throw new Problem('A key begins with mdkey_. Make one in Settings.');
  // A key with limits may not open this, and is good all the same.
  await new Api({ url, key }, 'login').ask('GET', '/dashboards?perPage=1').catch((error: unknown) => {
    if (!(error instanceof Refused) || error.status !== 403) throw error;
  });
  say(`Kept in ${await save({ url, key })}`);
}

async function dashboards(api: Api, flags: Flags): Promise<void> {
  const every: { ulid: string; name: string }[] = [];
  for (let page = 1; ; page++) {
    const query = new URLSearchParams({ perPage: '100', page: String(page) });
    if (flags.search !== undefined) query.set('search', flags.search);
    const found = await api.ask<{ ulid: string; name: string }[]>('GET', `/dashboards?${query}`);
    every.push(...found);
    if (found.length < 100) break;
  }
  if (flags.json) return say(JSON.stringify(every, null, 2));
  for (const one of every) say(`${one.ulid}  ${shown(one.name)}`);
}

async function exportTo(api: Api, folder: string, flags: Flags): Promise<void> {
  const { files, unreadable } = await api.ask<{ files: Files; unreadable: string[] }>(
    'GET',
    '/content-code/files',
  );
  const written = await writeFiles(folder, files);
  if (flags.json) return say(JSON.stringify({ written, unreadable }, null, 2));
  for (const name of written) say(name);
  for (const name of unreadable) tell(shown(`warning: ${name} was not written: it cannot be read there.`));
  const extra = Object.keys(await readFiles(folder)).filter(
    (name) => !(name in files) && !unreadable.includes(name),
  );
  for (const name of extra) tell(`warning: nothing there has the file ${shown(name)} any more.`);
  tell(`${Object.keys(files).length} files, ${written.length} of them changed.`);
}

async function planOf(api: Api, folder: string, flags: Flags, command: 'plan' | 'import'): Promise<void> {
  const files = await readFiles(folder);
  if (Object.keys(files).length === 0) throw new Problem(`There are no files of content in ${folder}.`);
  const prune = flags.prune ?? false;
  const plan = await api.ask<Plan>('POST', '/content-code/plan', { files, prune });
  await finish(plan, flags, command === 'plan', () =>
    api.ask<Plan>('POST', '/content-code/import', {
      files,
      prune,
      publish: flags.publish ?? false,
      review: plan.review,
    }),
  );
}

async function pull(api: Api, flags: Flags): Promise<void> {
  const prune = flags.prune ?? false;
  const plan = await api.ask<Plan>('POST', '/content-code/repository/plan', { prune });
  await finish(plan, flags, false, () =>
    api.ask<Plan>('POST', '/content-code/repository/import', {
      commit: plan.commit,
      prune,
      publish: flags.publish ?? false,
      review: plan.review,
    }),
  );
}

async function finish(plan: Plan, flags: Flags, only: boolean, apply: () => Promise<Plan>): Promise<void> {
  if (!flags.json) showPlan(plan);
  if (!plan.canApply) {
    if (flags.json) say(JSON.stringify(plan, null, 2));
    throw new Problem('Some files are wrong, so nothing was written.');
  }
  if (only || (changesOf(plan) === 0 && !flags.publish)) {
    if (flags.json) say(JSON.stringify(plan, null, 2));
    return;
  }
  if (!(await sure('Apply?', flags))) throw new Problem('Nothing was written.');
  const applied = await apply();
  if (flags.json) return say(JSON.stringify(applied, null, 2));
  say(`Applied. ${applied.published} dashboards published.`);
}

async function propose(api: Api, flags: Flags): Promise<void> {
  if (flags.message === undefined) throw new Problem('Say what changed with -m.');
  const made = await api.ask<{ branch: string; commit: string; files: number }>(
    'POST',
    '/content-code/repository/propose',
    { message: flags.message, ...(flags.branch === undefined ? {} : { branch: flags.branch }) },
  );
  say(flags.json ? JSON.stringify(made, null, 2) : `${made.files} files in the branch ${made.branch}`);
}

const wait = (ms: number) => new Promise((done) => setTimeout(done, ms));

async function report(api: Api, [kind, ulid]: string[], flags: Flags): Promise<void> {
  if ((kind !== 'dashboard' && kind !== 'card') || ulid === undefined) {
    throw new Problem('Say what: mad-dash report dashboard ULID, or report card ULID.');
  }
  const params: Record<string, string> = {};
  for (const text of flags.param ?? []) {
    const at = text.indexOf('=');
    if (at < 1) throw new Problem(`--param is NAME=VALUE, and not ${text}.`);
    params[text.slice(0, at)] = text.slice(at + 1);
  }
  if (kind === 'dashboard' && (flags.format ?? 'pdf') !== 'pdf') {
    throw new Problem('A whole dashboard is always a PDF. Ask for one card for another format.');
  }
  const format = flags.format ?? 'pdf';
  const place = kind === 'card' ? 'widgets' : 'dashboards';
  const asked = await api.ask<{ ulid: string }>('POST', `/${place}/${encodeURIComponent(ulid)}/exports`, {
    locale: flags.locale ?? 'en',
    params,
    ...(kind === 'card' ? { format } : {}),
  });
  const file = `/exports/${asked.ulid}`;
  for (let pause = 500; ; pause = Math.min(pause * 1.5, 5000)) {
    const { status } = await api.ask<{ status: string }>('GET', file);
    if (status === 'ready') break;
    if (status !== 'waiting' && status !== 'running') throw new Problem(`The file could not be made: ${status}.`);
    await wait(pause);
  }
  const out = flags.out ?? `${kind}-${ulid}.${format}`;
  const answer = await api.raw('GET', `${file}/file`);
  await writeFile(out, Buffer.from(await answer.arrayBuffer()));
  say(out);
}

async function anything(api: Api, [method, path, body]: string[]): Promise<void> {
  if (method === undefined || path === undefined || !path.startsWith('/')) {
    throw new Problem('Say what: mad-dash api GET /dashboards');
  }
  let sent: unknown;
  if (body !== undefined) {
    try {
      sent = JSON.parse(body);
    } catch {
      throw new Problem('What goes after the path is JSON.');
    }
  }
  const answer = await api.raw(method.toUpperCase(), path.replace(/^\/api\/v1(?=\/)/, ''), sent);
  process.stdout.write(Buffer.from(await answer.arrayBuffer()));
}

async function init(folder: string): Promise<void> {
  for (const [name, text] of [
    ['AGENTS.md', AGENTS],
    ['.github/workflows/mad-dash.yml', WORKFLOW],
  ] as const) {
    const path = join(folder, name);
    if (existsSync(path)) {
      tell(`${path} is there already, and stays as it is.`);
      continue;
    }
    await mkdir(dirname(path), { recursive: true });
    await writeFile(path, text);
    say(path);
  }
}

export async function run(args: string[]): Promise<void> {
  let parsed;
  try {
    parsed = parseArgs({ args, options, allowPositionals: true });
  } catch (error) {
    throw new Problem((error as Error).message);
  }
  const { values: flags, positionals } = parsed;
  const [command, ...rest] = positionals;
  if (flags.help || command === undefined) return say(HELP);
  if (command === 'login') return login();
  const folder = rest[0] ?? '.';
  if (command === 'init') return init(folder);

  const api = async () => new Api(await access(), command as Command);
  switch (command) {
    case 'dashboards':
      return dashboards(await api(), flags);
    case 'export':
      return exportTo(await api(), folder, flags);
    case 'plan':
    case 'import':
      return planOf(await api(), folder, flags, command);
    case 'pull':
      return pull(await api(), flags);
    case 'propose':
      return propose(await api(), flags);
    case 'report':
      return report(await api(), rest, flags);
    case 'api':
      return anything(await api(), rest);
    default:
      throw new Problem(`There is no command ${command}. See mad-dash --help.`);
  }
}
