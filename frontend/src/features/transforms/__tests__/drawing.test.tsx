import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router';
import { beforeAll, beforeEach, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import type { Flow } from '../flow/flow';
import { EditTransformPage, NewTransformPage } from '../pages/TransformFormPage';

let isPhone = false;
vi.hoisted(() => {
  globalThis.ResizeObserver ??= class {
    observe() {}
    unobserve() {}
    disconnect() {}
  } as unknown as typeof ResizeObserver;
  Element.prototype.hasPointerCapture ??= () => false;
  Element.prototype.scrollIntoView ??= () => {};
});
window.matchMedia = ((query: string) => ({
  matches: isPhone && query.includes('max-width'),
  media: query,
  addEventListener: () => {},
  removeEventListener: () => {},
})) as unknown as typeof window.matchMedia;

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
const PAID = 'WITH "paid" AS (\n...\n)\nSELECT * FROM "paid"';
const paid: Flow = {
  result: 'paid',
  blocks: [
    { id: 'orders', kind: 'table', from: [] },
    {
      id: 'paid',
      kind: 'filter',
      from: ['orders'],
      conditions: [{ column: 'total', op: '>', values: [{ type: 'number', text: '15' }] }],
    },
  ],
};
const column = (name: string, type: string) => ({ name, type });
const TABLES = [
  { name: 'orders', columns: [column('id', 'INTEGER'), column('total', 'DOUBLE')] },
  { name: 'customers', columns: [column('id', 'INTEGER'), column('state', 'VARCHAR')] },
];

const server = setupTestServer();
let saved: Record<string, unknown>[];
let written: Flow[];
let refusal: { reason: string; block: string } | null;
const made = (edited: object) => ({
  ulid: 'one',
  dataSourceUlid: HOME,
  name: 'sales',
  label: 'Vendas',
  description: null,
  sql: PAID,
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
  converts: null,
  rows: 1,
  publishedAt: null,
  lastRun: null,
  createdAt: null,
  updatedAt: null,
  ...edited,
});

function Explorer() {
  return <p>{`explorer ${useLocation().search}`}</p>;
}

function open(route: string, edited: object = {}, state?: object) {
  const save = async ({ request }: { request: Request }) => {
    saved.push((await request.json()) as Record<string, unknown>);
    return HttpResponse.json({ data: made(edited) });
  };
  const base = '*/api/v1/transforms';
  server.use(
    http.get('*/api/v1/lake', () => HttpResponse.json({ data: { dataSourceUlid: HOME } })),
    http.get(`${base}/limits`, () =>
      HttpResponse.json({
        data: { rows: 50_000, seconds: 540, python: { installed: false, enabled: false } },
      }),
    ),
    http.get(base, () => HttpResponse.json({ data: [] })),
    http.get(`${base}/:ulid`, () => HttpResponse.json({ data: made(edited) })),
    http.post(`${base}/flow`, () => HttpResponse.json({ data: paid })),
    http.post(`${base}/flow/sql`, async ({ request }) => {
      written.push(((await request.json()) as { flow: Flow }).flow);
      return refusal
        ? HttpResponse.json(
            { error: { code: 'transform.invalid', message: 'x', details: refusal } },
            { status: 422 },
          )
        : HttpResponse.json({ data: { sql: `query ${written.length}`, loose: [] } });
    }),
    http.post(base, save),
    http.put(`${base}/:ulid`, save),
    http.get(`*/api/v1/datasources/${HOME}/schema`, () =>
      HttpResponse.json({ data: { engine: 'lake', tables: TABLES } }),
    ),
    http.get('*/api/v1/snippets', () => HttpResponse.json({ data: [] })),
    http.get('*/api/v1/datasets/:ulid', () => HttpResponse.json({}, { status: 404 })),
  );
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[{ pathname: route, state }]}>
        <Routes>
          <Route path="/transforms/new" element={<NewTransformPage />} />
          <Route path="/transforms/:ulid/edit" element={<EditTransformPage />} />
          <Route path="/transforms/:ulid" element={<p>saved</p>} />
          <Route path="/explore" element={<Explorer />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

const steps = () => screen.findByRole('list', { name: 'Passos da tabela' });
const drawing = () => screen.getByRole('group', { name: 'Desenho da tabela' });

beforeAll(async () => void (await i18n.changeLanguage('pt-BR')));
beforeEach(() => {
  isPhone = false;
  saved = [];
  written = [];
  refusal = null;
});

it('makes a table of blocks with the keyboard, and saves the query of them', async () => {
  const user = userEvent.setup();
  open('/transforms/new');
  await user.type(await screen.findByLabelText('Como as pessoas vão chamar'), 'Vendas');
  await screen.findByRole('option', { name: 'orders' });
  await user.selectOptions(screen.getByLabelText('Trazer uma tabela'), 'orders');
  within(await steps())
    .getByRole('button', { name: 'Acrescentar um passo depois de orders' })
    .focus();
  await user.keyboard('{Enter}');
  await user.click(await screen.findByRole('menuitem', { name: 'Filtrar' }));
  await user.selectOptions(await screen.findByLabelText('Coluna da condição 1'), 'total');
  await user.selectOptions(screen.getByLabelText('Comparação da condição 1'), '>');
  await user.type(screen.getByLabelText('Valor da condição 1'), '15');
  await waitFor(() =>
    expect(written.at(-1)).toEqual({
      result: 'filtro',
      blocks: [
        { id: 'orders', kind: 'table', from: [] },
        { ...paid.blocks[1], id: 'filtro' },
      ],
    }),
  );
  const save = screen.getByRole('button', { name: 'Criar e gerar agora' });
  await waitFor(() => expect(save).toBeEnabled());
  await user.click(save);
  await waitFor(() => expect(saved[0]).toMatchObject({ sql: `query ${written.length}` }));
});

it('opens and saves without touching the query', async () => {
  const user = userEvent.setup();
  open('/transforms/one/edit');
  expect(within(await steps()).getAllByRole('listitem')).toHaveLength(2);
  expect(
    screen.getByText('Fica com as linhas em que total é maior que 15', { exact: false }),
  ).toBeVisible();
  await user.click(screen.getByRole('button', { name: 'SQL' }));
  expect(screen.getByLabelText('sql-editor')).toHaveValue(PAID);
  await user.click(screen.getByRole('button', { name: 'Desenho' }));
  await steps();
  await user.click(screen.getByRole('button', { name: 'Salvar' }));
  await waitFor(() => expect(saved[0]).toMatchObject({ sql: PAID }));
  expect(written).toEqual([]);
});

it('says which block is not finished, and does not save the query of before', async () => {
  const user = userEvent.setup();
  refusal = { reason: 'condition', block: 'paid' };
  open('/transforms/one/edit');
  await steps();
  await user.click(screen.getByRole('button', { name: 'Acrescentar condição' }));
  expect(await screen.findByText('Falta terminar uma condição de “paid”.')).toBeVisible();
  expect(screen.getByRole('button', { name: 'Salvar' })).toBeDisabled();
  expect(within(drawing()).getByRole('button', { name: /^paid.*Falta terminar$/ })).toBeVisible();

  // The query is still the one from before, and changing it by hand draws it again.
  await user.click(screen.getByRole('button', { name: 'SQL' }));
  expect(screen.getByText(/O SQL abaixo é o de antes dele/)).toBeVisible();
  await user.type(screen.getByLabelText('sql-editor'), ' ');
  expect(screen.queryByText(/O SQL abaixo é o de antes dele/)).toBeNull();
  expect(screen.getByRole('button', { name: 'Salvar' })).toBeEnabled();
});

it('goes through the drawing with the arrows, and takes a block away with Delete', async () => {
  const user = userEvent.setup();
  open('/transforms/one/edit');
  await steps();
  const block = (name: RegExp) => within(drawing()).getByRole('button', { name });
  block(/^paid/).focus();
  await user.keyboard('{ArrowLeft}');
  expect(block(/^orders/)).toHaveFocus();
  expect(block(/^orders/)).toHaveAttribute('aria-pressed', 'true');
  await user.keyboard('{ArrowRight}{Delete}');
  await waitFor(() => expect(written).toEqual([{ result: 'orders', blocks: [paid.blocks[0]] }]));
});

it('is a list on a phone', async () => {
  isPhone = true;
  open('/transforms/one/edit');
  await steps();
  expect(screen.queryByRole('group', { name: 'Desenho da tabela' })).toBeNull();
  expect(screen.getByLabelText('Valor da condição 1')).toHaveValue('15');
});

it('shows a question over a model as blocks, which change in the explorer', async () => {
  const user = userEvent.setup();
  const question = {
    query: {
      dimensions: [{ field: 'state' }],
      metrics: ['bought'],
      filters: [{ field: 'total', op: '>', value: 15 }],
      orderBy: [],
    },
    display: { type: 'table' },
  };
  open('/transforms/one/edit', { sql: null, datasetUlid: 'model', question });
  const names = within(await steps())
    .getAllByRole('listitem')
    .map((item) => item.querySelector('p')?.textContent);
  expect(names).toEqual(['Modelo', 'Filtrar', 'AgruparVira a tabela']);
  expect(within(drawing()).getAllByRole('button')).toHaveLength(3);

  // Its rows are counted by one more step over its answer, and only where there are some.
  const asked: { spec: { query: { metrics: string[]; steps?: { measures: object[] }[] } } }[] = [];
  server.use(
    http.post('*/api/v1/widgets/preview', async ({ request }) => {
      const sent = (await request.json()) as (typeof asked)[number];
      asked.push(sent);
      const key = sent.spec.query.steps ? 'n' : 'state';
      return HttpResponse.json({
        data: {
          block: {
            type: 'table',
            id: 't',
            columns: [{ key, label: key }],
            rows: [{ [key]: key === 'n' ? 27 : 'SP' }],
          },
          columns: [],
        },
      });
    }),
  );
  await user.click(screen.getByRole('button', { name: 'Ver as linhas e contar' }));
  expect(await screen.findByText('Saem 27 linhas')).toBeVisible();
  expect(await screen.findByText('SP')).toBeVisible();
  expect(asked.find(({ spec }) => spec.query.steps)?.spec.query).toMatchObject({
    metrics: ['bought'],
    steps: [{ measures: [{ agg: 'count', field: '*' }] }],
  });
  await user.click(within(drawing()).getByRole('button', { name: /^Filtrar/ }));
  expect(screen.getByText('As linhas desta pergunta aparecem em: Agrupar.')).toBeVisible();

  await user.click(screen.getByRole('link', { name: 'Mudar no Explorar' }));
  expect(await screen.findByText(/^explorer \?q=.+&generated=one$/)).toBeVisible();
});

it('saves the question that comes back from the explorer', async () => {
  const user = userEvent.setup();
  const spec = { query: { dimensions: [], metrics: ['bought'], filters: [], orderBy: [] } };
  open(
    '/transforms/one/edit',
    { sql: null, datasetUlid: 'model', question: {} },
    {
      datasetUlid: 'model',
      spec,
    },
  );
  await steps();
  await user.click(screen.getByRole('button', { name: 'Salvar' }));
  await waitFor(() => expect(saved[0]).toMatchObject({ datasetUlid: 'model', question: spec }));
});

it('counts what goes in and out of a block when somebody asks, and warns of a join that multiplies', async () => {
  const user = userEvent.setup();
  const joined: Flow = {
    result: 'both',
    blocks: [
      ...paid.blocks,
      { id: 'customers', kind: 'table', from: [] },
      {
        id: 'both',
        kind: 'join',
        join: 'left',
        from: ['paid', 'customers'],
        on: [{ left: 'id', right: 'id' }],
      },
    ],
  };
  const asked: { block: string; flow: Flow; dataSourceUlid: string }[] = [];
  let repeated = 2;
  open('/transforms/one/edit');
  server.use(
    http.post('*/api/v1/transforms/flow', () => HttpResponse.json({ data: joined })),
    http.post('*/api/v1/transforms/flow/preview', () =>
      HttpResponse.json({
        data: {
          columns: [{ name: 'id', type: 'number' }],
          rows: [[7]],
          rowCount: 1,
          execMs: 3,
          truncated: false,
        },
      }),
    ),
    http.post('*/api/v1/transforms/flow/counts', async ({ request }) => {
      asked.push((await request.json()) as (typeof asked)[number]);
      return HttpResponse.json({
        data: {
          in: [
            { block: 'paid', rows: 1200 },
            { block: 'customers', rows: 40 },
          ],
          out: 1350,
          repeated,
        },
      });
    }),
  );
  await steps();
  expect(asked).toEqual([]);
  await user.click(screen.getByRole('button', { name: 'Ver as linhas e contar' }));
  expect(await screen.findByText('1.350 linhas')).toBeVisible();
  expect(screen.getByText('Entram de paid').parentElement).toHaveTextContent('1.200 linhas');
  expect(screen.getByRole('alert')).toHaveTextContent(
    /2 valores de id aparecem mais de uma vez em customers/,
  );
  expect(asked).toMatchObject([{ block: 'both', dataSourceUlid: HOME }]);

  // Only what a block is made of goes with it.
  repeated = 0;
  await user.click(within(drawing()).getByRole('button', { name: /^paid/ }));
  await user.click(screen.getByRole('button', { name: 'Ver as linhas e contar' }));
  await waitFor(() => expect(asked).toHaveLength(2));
  expect(asked[1].flow).toEqual({ result: 'paid', blocks: paid.blocks });
  expect(screen.queryByRole('alert')).toBeNull();
});
