import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { MemoryRouter, Route, Routes } from 'react-router';
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { tableNameOf } from '../lib/state';
import { EditTransformPage, NewTransformPage } from '../pages/TransformFormPage';
import { TransformPage } from '../pages/TransformPage';
import { TransformsPage } from '../pages/TransformsPage';
import type { AskedQuestion, Transform, TransformRun, Version } from '../types';

vi.hoisted(() => {
  window.matchMedia ??= ((query: string) => ({
    matches: false,
    media: query,
    addEventListener: () => {},
    removeEventListener: () => {},
  })) as unknown as typeof window.matchMedia;
});
globalThis.ResizeObserver ??= class {
  observe() {}
  unobserve() {}
  disconnect() {}
} as unknown as typeof ResizeObserver;

vi.mock('@/shared/ui/sql-editor', () => ({
  __esModule: true,
  default: ({ value, onChange }: { value?: string; onChange?: (value: string) => void }) => (
    <textarea
      aria-label="sql-editor"
      value={value ?? ''}
      onChange={(event) => onChange?.(event.target.value)}
    />
  ),
}));

const HOME = '01J0000000000000000000LAKE';
const run = (edited: Partial<TransformRun> = {}): TransformRun => ({
  ulid: '01J0000000000000000000RUN1',
  kind: 'whole',
  status: 'published',
  scheduled: false,
  rowsRead: 12,
  rows: 12,
  checks: [],
  error: null,
  driverMessage: null,
  output: null,
  startedAt: null,
  finishedAt: null,
  createdAt: '2026-12-26T09:00:00Z',
  ...edited,
});
const transform = (edited: Partial<Transform> = {}): Transform => ({
  ulid: '01J00000000000000000TABLE1',
  dataSourceUlid: HOME,
  name: 'vendas_por_mes',
  label: 'Vendas por mês',
  description: null,
  sql: 'SELECT id, day FROM orders',
  code: null,
  datasetUlid: null,
  question: null,
  mode: 'whole',
  changedColumn: null,
  overlap: 0,
  key: [],
  reads: ['orders'],
  from: [],
  tags: [],
  checks: [],
  opening: null,
  ruled: false,
  converts: null,
  rows: 12,
  publishedAt: '2026-12-26T09:01:00Z',
  lastRun: run(),
  createdAt: null,
  updatedAt: null,
  ...edited,
});

const version = (number: number): Version => ({
  version: number,
  label: 'Vendas por mês',
  description: null,
  changes: number === 1 ? [] : [{ changed: ['query'] }],
  restoredFrom: null,
  createdBy: { ulid: 'U', name: 'Ana' },
  createdAt: '2026-12-26T09:00:00Z',
  content: { sql: `SELECT ${number}`, code: null, mode: 'whole', tags: [] },
});

const server = setupTestServer();
let sent: Record<string, unknown>[];
let python = { installed: false, enabled: false };
let role: string;
function serve(all: Transform[], home: string | null = HOME) {
  const base = '*/api/v1/transforms';
  const take = async ({ request }: { request: Request }) => {
    sent.push((await request.json()) as Record<string, unknown>);
    return HttpResponse.json({ data: transform() });
  };
  server.use(
    http.get('*/api/v1/auth/me', () =>
      HttpResponse.json({ data: { organizations: [{ ulid: 'O', current: true, role }] } }),
    ),
    http.get('*/api/v1/transform-schedules', () => HttpResponse.json({ data: [] })),
    http.post('*/api/v1/transform-schedules', take),
    http.get(`${base}/:ulid/versions`, () =>
      HttpResponse.json({ data: [version(2), version(1)], meta: { total: 2 } }),
    ),
    http.post(`${base}/:ulid/versions/:version/restore`, ({ params }) => {
      sent.push({ restored: params.version });
      return HttpResponse.json({ data: transform() });
    }),
    http.put(`${base}/:ulid/opening`, take),
    http.get('*/api/v1/lake', () => HttpResponse.json({ data: { dataSourceUlid: home } })),
    http.get(`${base}/limits`, () =>
      HttpResponse.json({ data: { rows: 50_000, seconds: 540, python } }),
    ),
    http.get(base, () => HttpResponse.json({ data: all })),
    http.get(`${base}/:ulid`, () => HttpResponse.json({ data: all[0] })),
    http.get(`${base}/:ulid/runs`, () =>
      HttpResponse.json({ data: all[0]?.lastRun ? [all[0].lastRun] : [], meta: { total: 1 } }),
    ),
    http.post(base, take),
    http.put(`${base}/:ulid`, take),
    http.post(`${base}/:ulid/runs`, take),
    http.get(`*/api/v1/datasources/${HOME}/schema`, () =>
      HttpResponse.json({ data: { tables: [] } }),
    ),
    http.post(`*/api/v1/datasources/${HOME}/query`, () =>
      HttpResponse.json({
        data: {
          columns: [
            { name: 'id', type: 'number' },
            { name: 'day', type: 'date' },
            { name: 'city', type: 'string' },
          ],
          rows: [[1, '2026-01-01', 'Recife']],
          rowCount: 1,
          execMs: 3,
          truncated: false,
        },
      }),
    ),
    http.get('*/api/v1/snippets', () => HttpResponse.json({ data: [] })),
  );
}
function open(route: string, state?: AskedQuestion) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[{ pathname: route, state }]}>
        <Routes>
          <Route path="/transforms" element={<TransformsPage />} />
          <Route path="/transforms/new" element={<NewTransformPage />} />
          <Route path="/transforms/:ulid" element={<TransformPage />} />
          <Route path="/transforms/:ulid/edit" element={<EditTransformPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

beforeAll(async () => void (await i18n.changeLanguage('pt-BR')));
beforeEach(() => {
  sent = [];
  python = { installed: false, enabled: false };
  role = 'editor';
});

describe('the list', () => {
  it('goes to the lake when there is nothing to read', async () => {
    serve([], null);
    open('/transforms');
    expect(await screen.findByRole('link', { name: 'Abrir o lake' })).toHaveAttribute(
      'href',
      '/lake',
    );
  });

  it('shows what each table is made of, and how it is', async () => {
    serve([transform({ lastRun: run({ status: 'failed', error: 'query.failed' }) })]);
    open('/transforms');
    expect(await screen.findByRole('link', { name: 'Vendas por mês' })).toBeInTheDocument();
    expect(screen.getByText('feita de orders')).toBeInTheDocument();
    expect(screen.getByText('Falhou')).toBeInTheDocument();
  });
});

it('keeps a schedule for the tables with a label', async () => {
  serve([transform({ tags: ['noite'] })]);
  const user = userEvent.setup();
  open('/transforms');
  await user.click(await screen.findByRole('button', { name: 'Novo horário' }));
  await user.type(screen.getByLabelText('Nome'), 'De madrugada');
  await user.click(screen.getByRole('button', { name: 'Acrescentar a etiqueta noite' }));
  await user.click(screen.getByRole('button', { name: 'Salvar' }));
  await waitFor(() =>
    expect(sent[0]).toMatchObject({
      name: 'De madrugada',
      tags: ['noite'],
      schedule: { kind: 'daily', hour: 6 },
    }),
  );
});

describe('making one', () => {
  it('asks for the column and the key only after the query ran', async () => {
    serve([]);
    const user = userEvent.setup();
    open('/transforms/new');
    await user.type(await screen.findByLabelText('Como as pessoas vão chamar'), 'Vendas do Mês');
    expect(screen.getByLabelText('Nome da tabela')).toHaveValue('vendas_do_mes');
    await user.click(screen.getByRole('button', { name: 'SQL' }));
    await user.type(screen.getByLabelText('sql-editor'), 'SELECT * FROM orders');
    const only = screen.getByRole('radio', { name: /Só o que mudou/ });
    expect(only).toBeDisabled();
    await user.click(screen.getByRole('button', { name: /Executar/ }));
    await waitFor(() => expect(only).toBeEnabled());
    await user.click(only);
    await user.type(screen.getByLabelText('Etiquetas (opcional)'), 'Toda  Noite{Enter}');
    expect(screen.getByRole('button', { name: 'Tirar a etiqueta toda noite' })).toBeVisible();
    await user.click(screen.getByRole('checkbox', { name: 'A tabela tem um mínimo de linhas' }));
    const save = screen.getByRole('button', { name: 'Criar e gerar agora' });
    expect(save).toBeDisabled();
    await user.selectOptions(screen.getByLabelText('Coluna que mostra o que mudou'), 'day');
    await user.click(screen.getByRole('checkbox', { name: 'id' }));
    await user.click(save);
    await waitFor(() =>
      expect(sent).toEqual([
        {
          dataSourceUlid: HOME,
          name: 'vendas_do_mes',
          label: 'Vendas do Mês',
          description: null,
          sql: 'SELECT * FROM orders',
          mode: 'changed',
          changedColumn: 'day',
          overlap: 24,
          key: ['id'],
          tags: ['toda noite'],
          checks: [{ kind: 'rows', columns: [], limit: 1, holds: true }],
        },
      ]),
    );
  });

  it('keeps a question of the explorer over its model', async () => {
    serve([]);
    const spec = { query: { dimensions: ['city'] } };
    const user = userEvent.setup();
    open('/transforms/new', { datasetUlid: 'model', spec });
    await user.type(await screen.findByLabelText('Como as pessoas vão chamar'), 'Cidades');
    expect(screen.queryByLabelText('sql-editor')).toBeNull();
    await user.click(screen.getByRole('button', { name: 'Criar e gerar agora' }));
    await waitFor(() => expect(sent[0]).toMatchObject({ datasetUlid: 'model', question: spec }));
    expect(sent[0]).not.toHaveProperty('sql');
  });

  it('says what is wrong with the query in words of the person', async () => {
    serve([transform()]);
    server.use(
      http.put('*/api/v1/transforms/:ulid', () =>
        HttpResponse.json(
          { error: { code: 'transform.invalid', message: 'x', details: { reason: 'cycle' } } },
          { status: 422 },
        ),
      ),
    );
    open('/transforms/one/edit');
    await userEvent.click(await screen.findByRole('button', { name: 'Salvar' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('seria feita dela mesma');
  });
});

describe('Python', () => {
  const tables = () =>
    server.use(
      http.get(`*/api/v1/datasources/${HOME}/schema`, () =>
        HttpResponse.json({ data: { tables: [{ name: 'orders', columns: [] }] } }),
      ),
    );

  it('is not offered where nobody turned it on', async () => {
    python = { installed: true, enabled: false };
    serve([]);
    open('/transforms/new');
    await screen.findByText(/Cada vez pode trazer/); // what may be made here is known by then
    expect(screen.queryByRole('radio', { name: 'Python' })).toBeNull();
  });

  it('is tried, and made whole of the tables that were chosen', async () => {
    python = { installed: true, enabled: true };
    serve([]);
    tables();
    let tried: unknown;
    server.use(
      http.post('*/api/v1/transforms/try', async ({ request }) => {
        tried = await request.json();
        return HttpResponse.json({
          data: {
            columns: [{ name: 'city', type: 'VARCHAR' }],
            rows: [['<img src=x onerror=alert(1)>']],
            count: 1,
            ms: 4,
            said: '<b>done</b>',
            failure: null,
          },
        });
      }),
    );
    const user = userEvent.setup();
    const { container } = open('/transforms/new');
    await user.type(await screen.findByLabelText('Como as pessoas vão chamar'), 'Cidades');
    await user.click(await screen.findByRole('radio', { name: 'Python' }));
    expect(screen.queryByRole('radio', { name: /Só o que mudou/ })).toBeNull();
    const save = screen.getByRole('button', { name: 'Criar e gerar agora' });
    expect(save).toBeDisabled();
    await user.click(await screen.findByRole('checkbox', { name: 'orders' }));
    const code = screen.getByLabelText<HTMLTextAreaElement>('Código').value;
    expect(code).toContain('def transform(orders):');
    await user.click(screen.getByRole('button', { name: 'Testar' }));
    expect(await screen.findByText('<img src=x onerror=alert(1)>')).toBeInTheDocument();
    expect(screen.getByText('<b>done</b>')).toBeInTheDocument();
    expect(container.querySelector('img')).toBeNull();
    expect(tried).toEqual({ dataSourceUlid: HOME, code, reads: ['orders'] });
    await user.click(save);
    await waitFor(() =>
      expect(sent[0]).toMatchObject({ code, reads: ['orders'], mode: 'whole', name: 'cidades' }),
    );
    expect(sent[0]).not.toHaveProperty('sql');
  });

  it('shows what the code printed when it failed', async () => {
    serve([
      transform({
        sql: null,
        code: 'def transform(orders): boom',
        lastRun: run({
          status: 'failed',
          error: 'transform.code_failed',
          output: "3: KeyError: 'x'",
        }),
      }),
    ]);
    open('/transforms/one');
    expect(await screen.findByText("3: KeyError: 'x'")).toBeInTheDocument();
    expect(screen.getByText('def transform(orders): boom')).toBeInTheDocument();
    expect(screen.getByText('O código deu erro.')).toBeInTheDocument();
  });
});

describe('one of them', () => {
  it('suggests to read less when it was too much, with the number', async () => {
    serve([
      transform({
        lastRun: run({ status: 'failed', error: 'transform.too_many_rows', rows: null }),
      }),
    ]);
    open('/transforms/one');
    const alert = await screen.findByRole('alert');
    await waitFor(() => expect(alert).toHaveTextContent('mais de 50.000 linhas'));
    expect(alert).toHaveTextContent('Só o que mudou');
    expect(alert).toHaveTextContent('continua com os dados de antes');
  });

  it('says what a check found, and lets the rows in when somebody decides it', async () => {
    const check = { id: '1', kind: 'filled' as const, columns: ['city'], limit: 0, holds: true };
    serve([
      transform({
        checks: [check],
        lastRun: run({
          status: 'failed',
          error: 'transform.check_failed',
          checks: [{ ...check, ok: false, found: 3 }],
        }),
      }),
    ]);
    open('/transforms/one');
    expect(await screen.findByRole('alert')).toHaveTextContent('Linhas sem valor em city: 3.');
    await userEvent.click(screen.getByRole('button', { name: /publicar mesmo assim/ }));
    await waitFor(() => expect(sent).toEqual([{ anyway: true }]));
  });

  it('makes all of it again when only what changed is read', async () => {
    serve([transform({ mode: 'changed', changedColumn: 'day', key: ['id'] })]);
    open('/transforms/one');
    await userEvent.click(await screen.findByRole('button', { name: 'Refazer tudo' }));
    await waitFor(() => expect(sent).toEqual([{ whole: true }]));
  });
});

describe('who sees it', () => {
  it('is not for an editor to decide', async () => {
    serve([transform()]);
    open('/transforms/one');
    expect(await screen.findByText('Quem vê')).toBeInTheDocument();
    await screen.findByText('Versão 1');
    expect(screen.queryByRole('button', { name: 'Abrir para mais pessoas' })).toBeNull();
  });

  it('says why a table with rows that have rules is closed', async () => {
    role = 'admin';
    serve([transform({ ruled: true })]);
    open('/transforms/one');
    expect(await screen.findByText(/esta tabela não segue essas regras/)).toBeVisible();
    expect(await screen.findByRole('button', { name: 'Abrir para mais pessoas' })).toBeEnabled();
  });

  it('is opened by an administrator, who is told what it means', async () => {
    role = 'admin';
    serve([transform()]);
    const user = userEvent.setup();
    open('/transforms/one');
    await user.click(await screen.findByRole('button', { name: 'Abrir para mais pessoas' }));
    expect(screen.getByRole('alertdialog')).toHaveTextContent('vão ver todas as linhas');
    expect(sent).toEqual([]);
    await user.click(screen.getByRole('button', { name: 'Abrir para mais pessoas' }));
    await waitFor(() => expect(sent).toEqual([{ open: true }]));
  });
});

it('goes back to a version, but not to the one of now', async () => {
  serve([transform()]);
  open('/transforms/one');
  await userEvent.click(await screen.findByRole('button', { name: 'Voltar à versão 1' }));
  await waitFor(() => expect(sent).toEqual([{ restored: '1' }]));
  expect(screen.queryByRole('button', { name: 'Voltar à versão 2' })).toBeNull();
});

it('gives a table a name that a database takes', () => {
  expect(['Vendas do Mês', '2026 – total', 'São João / PE'].map(tableNameOf)).toEqual([
    'vendas_do_mes',
    't_2026_total',
    'sao_joao_pe',
  ]);
});
