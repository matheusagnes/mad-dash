import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { MemoryRouter, Route, Routes } from 'react-router';
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { makeDatasource } from '@/features/datasources/__tests__/fixtures';
import { useCurrentRole } from '@/features/organizations/queries';
import { setupTestServer } from '@/test/msw';
import { EditLakeTablePage } from '../pages/EditLakeTablePage';
import { LakePage } from '../pages/LakePage';
import { LakeTablePage } from '../pages/LakeTablePage';
import { NewLakePage } from '../pages/NewLakePage';
import type { LakeState, LakeTable, Wish } from '../types';
import { makeOffer, makeRun, makeState, makeTable, SOURCE } from './fixtures';

vi.mock('@/features/organizations/queries', () => ({ useCurrentRole: vi.fn() }));

globalThis.ResizeObserver ??= class {
  observe() {}
  unobserve() {}
  disconnect() {}
} as unknown as typeof ResizeObserver;

const server = setupTestServer();
const refuse = (code: string, field?: string) =>
  HttpResponse.json({ error: { code, message: code, details: { field } } }, { status: 422 });
const table = (name: string, rowCount: number) => ({
  name,
  schema: null,
  rowCount,
  sizeBytes: null,
  comment: null,
  indexes: [{ name: 'i', columns: ['updated_at'], isUnique: false }],
  foreignKeys: [],
  columns: [
    { name: 'id', type: 'bigint', isPrimary: true },
    { name: 'updated_at', type: 'datetime', isPrimary: false },
  ],
});

/** What the pretend server has, and what it was asked to make. */
let made: (Wish & { sourceTable: string })[];
function serve(state: LakeState, tables: LakeTable[]) {
  const base = '*/api/v1/lake';
  server.use(
    http.get(base, () => HttpResponse.json({ data: state })),
    http.get(`${base}/tables`, () => HttpResponse.json({ data: tables })),
    http.get(`${base}/tables/:ulid`, () => HttpResponse.json({ data: tables[0] })),
    http.get(`${base}/tables/:ulid/runs`, () =>
      HttpResponse.json({
        data: tables[0]?.lastRun ? [tables[0].lastRun] : [],
        meta: { total: 1 },
      }),
    ),
    http.get(`${base}/datasources/:ulid/table`, ({ request }) =>
      HttpResponse.json({ data: makeOffer(new URL(request.url).searchParams.get('table') ?? '') }),
    ),
    http.get(`${base}/datasources/:ulid/pace`, () =>
      HttpResponse.json({ data: { rowsPerSecond: 0, hours: null } }),
    ),
    http.post(`${base}/tables`, async ({ request }) => {
      made.push((await request.json()) as (typeof made)[number]);
      return HttpResponse.json({ data: makeTable() }, { status: 201 });
    }),
    http.get('*/api/v1/datasources', () =>
      HttpResponse.json({
        data: [
          makeDatasource({ ulid: SOURCE, name: 'ERP Loja' }),
          makeDatasource({ ulid: 'other', name: 'Armazém', engine: 'bigquery' }),
        ],
      }),
    ),
    http.get(`*/api/v1/datasources/${SOURCE}/schema`, () =>
      HttpResponse.json({
        data: { tables: [table('clientes', 50_000), table('log_acesso', 48_000_000)] },
      }),
    ),
    http.post(`*/api/v1/datasources/${SOURCE}/test`, () =>
      HttpResponse.json({ data: { ok: true, steps: [] } }),
    ),
    http.get('*/api/v1/organization', () =>
      HttpResponse.json({ data: { ulid: 'o', name: 'Loja', timezone: 'America/Sao_Paulo' } }),
    ),
  );
}

function open(route: string) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[route]}>
        <Routes>
          <Route path="/lake" element={<LakePage />} />
          <Route path="/lake/new" element={<NewLakePage />} />
          <Route path="/lake/:ulid" element={<LakeTablePage />} />
          <Route path="/lake/:ulid/edit" element={<EditLakeTablePage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}
const as = (role: 'admin' | 'editor') =>
  vi
    .mocked(useCurrentRole)
    .mockReturnValue({
      role,
      isAdmin: role === 'admin',
      can: () => role === 'admin',
      isPending: false,
    });

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
beforeEach(() => {
  made = [];
  as('admin');
});

describe('a server without a lake', () => {
  const off = makeState({ enabled: false, working: false, temporary: null, folder: null });
  it('tells an administrator what comes next, and an editor whom to talk to', async () => {
    serve(off, []);
    const page = open('/lake');
    expect(await screen.findByText(/MD_LAKE_SOCKET/)).toBeVisible();
    page.unmount();

    as('editor');
    open('/lake');
    expect(await screen.findByText('Fale com um administrador.')).toBeVisible();
    expect(screen.queryByText(/MD_LAKE/)).not.toBeInTheDocument();
  });

  it('warns about a small temporary disk, and goes on', async () => {
    serve(makeState({ temporary: { limit: 4096, free: 1024, enough: false } }), []);
    open('/lake');
    expect(await screen.findByText(/Há 1 GB livres/)).toBeVisible();
    expect(await screen.findByRole('link', { name: 'Criar meu lake' })).toBeVisible();
  });
});

describe('the assistant', () => {
  const next = () => screen.getByRole('button', { name: 'Continuar' });

  it('goes from an empty lake to a copy with the keyboard alone', async () => {
    serve(makeState(), []);
    open('/lake');
    const user = userEvent.setup();
    const reach = async (target: () => HTMLElement) => {
      for (let i = 0; i < 60 && document.activeElement !== target(); i++) await user.tab();
      expect(target()).toHaveFocus();
    };
    await screen.findByText('Já conectados: ERP Loja');
    await reach(() => screen.getByRole('link', { name: 'Criar meu lake' }));
    await user.keyboard('{Enter}');

    expect(await screen.findByText('Ainda não dá para copiar de: Armazém.')).toBeVisible();
    await reach(() => screen.getByRole('radio', { name: /ERP Loja/ }));
    await user.keyboard(' ');
    await reach(next);
    await user.keyboard('{Enter}');

    expect(await screen.findByRole('heading', { level: 2 })).toHaveFocus();
    await reach(() => screen.getByRole('checkbox', { name: 'clientes' }));
    await user.keyboard(' ');
    expect(await screen.findByText('1 dado pessoal')).toBeVisible();
    expect(screen.getByText('1 para olhar')).toBeInTheDocument();
    await reach(next);
    await user.keyboard('{Enter}');
    await screen.findByText('Cuidado com o seu banco');
    await reach(next);
    await user.keyboard('{Enter}');
    await screen.findByText('Se algo não estiver certo');
    await reach(next);
    await user.keyboard('{Enter}');
    expect(await screen.findByText('1 coluna não copiada')).toBeVisible();
    await reach(() => screen.getByRole('button', { name: 'Criar e copiar agora' }));
    await user.keyboard('{Enter}');

    await waitFor(() => expect(made).toHaveLength(1));
    expect(made[0]).toMatchObject({
      sourceTable: 'clientes',
      mode: 'changed',
      schedule: { kind: 'daily', hour: 6, timezone: 'America/Sao_Paulo' },
    });
    expect(await screen.findByRole('heading', { name: 'Lake' })).toBeVisible();
  });

  it('stays at the connection that does not open, and says why', async () => {
    serve(makeState(), []);
    server.use(
      http.post(`*/api/v1/datasources/${SOURCE}/test`, () =>
        HttpResponse.json({
          data: { ok: false, steps: [{ name: 'connect', ok: false, reason: 'auth_failed' }] },
        }),
      ),
    );
    open('/lake/new');
    await userEvent.click(await screen.findByRole('radio', { name: /ERP Loja/ }));
    await userEvent.click(next());
    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent('Não conseguimos conectar em ERP Loja.');
    expect(within(alert).getByRole('link')).toHaveAttribute('href', `/connections/${SOURCE}`);
    expect(screen.queryByRole('checkbox')).not.toBeInTheDocument();
  });

  it('asks again only for the tables that were refused', async () => {
    serve(makeState(), []);
    let refused = 0;
    server.use(
      http.post('*/api/v1/lake/tables', async ({ request }) => {
        const wish = (await request.clone().json()) as (typeof made)[number];
        if (wish.sourceTable !== 'log_acesso' || refused++ > 0) return undefined;
        return refuse('lake.invalid', 'columns');
      }),
    );
    open('/lake/new');
    await userEvent.click(await screen.findByRole('radio', { name: /ERP Loja/ }));
    await userEvent.click(next());
    await userEvent.click(await screen.findByRole('checkbox', { name: 'clientes' }));
    await userEvent.click(screen.getByRole('checkbox', { name: 'log_acesso' }));
    expect(await screen.findByText('2 tabelas marcadas', { exact: false })).toBeVisible();
    for (const seen of ['Cuidado com o seu banco', 'Se algo não estiver certo', 'Dados pessoais']) {
      await userEvent.click(next());
      await screen.findByText(seen);
    }
    await userEvent.click(screen.getByRole('button', { name: 'Criar e copiar agora' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Reveja as colunas');
    await userEvent.click(screen.getByRole('button', { name: 'Tentar as que faltam' }));
    await waitFor(() =>
      expect(made.map((wish) => wish.sourceTable)).toEqual(['clientes', 'log_acesso']),
    );
  });
});

describe('a copy', () => {
  it('that did not pass its checks waits for a person', async () => {
    const run = makeRun({
      status: 'held',
      receipt: {
        rows: 50_000,
        arrived: 120,
        removed: 0,
        missing: 0,
        checks: [{ id: 'one', ok: false, found: 340 }],
      },
    });
    serve(makeState(), [makeTable({ state: 'held', lastRun: run })]);
    let settled = '';
    server.use(
      http.post('*/api/v1/lake/tables/:ulid/runs/:run/:what', ({ params }) => {
        settled = String(params.what);
        return HttpResponse.json({ data: makeTable() });
      }),
    );
    open('/lake/one');
    expect(await screen.findByText('Há linhas com o mesmo valor em id: 340.')).toBeVisible();
    expect(screen.getByText(/Os dashboards seguem com os dados de/)).toBeVisible();
    await userEvent.click(screen.getByRole('button', { name: 'Mostrar mesmo assim' }));
    await waitFor(() => expect(settled).toBe('publish'));
  });

  it.each([
    ['datasource.unreachable', 'Não conseguimos falar com o banco de origem.', 'Ver a conexão'],
    ['lake.source_changed', /A tabela mudou na origem/, 'Rever as colunas'],
    ['lake.no_space', /Acabou o espaço do lake/, null],
    ['lake.key_unknown', /pôr a chave anterior em APP_PREVIOUS_KEYS/, null],
    ['some.other', /por um motivo que não conhecemos/, null],
  ])(
    'that failed with %s says what happened, what stays and what to do',
    async (error, said, link) => {
      serve(makeState(), [
        makeTable({ state: 'failed', lastRun: makeRun({ status: 'failed', error }) }),
      ]);
      open('/lake/one');
      const alert = await screen.findByRole('alert');
      expect(within(alert).getByText(said)).toBeVisible();
      expect(alert).toHaveTextContent('Os dashboards seguem com os dados de');
      if (link) expect(within(alert).getByRole('link', { name: link })).toBeVisible();
    },
  );

  it('is only stopped by an administrator', async () => {
    serve(makeState(), [makeTable()]);
    const page = open('/lake/one');
    expect(await screen.findByRole('button', { name: 'Parar de copiar' })).toBeVisible();
    page.unmount();

    as('editor');
    open('/lake/one');
    expect(await screen.findByRole('button', { name: 'Atualizar agora' })).toBeVisible();
    expect(screen.queryByRole('button', { name: 'Parar de copiar' })).not.toBeInTheDocument();
  });

  it('keeps what was chosen when it is edited', async () => {
    as('editor');
    serve(makeState(), [makeTable()]);
    let sent: Wish | undefined;
    server.use(
      http.put('*/api/v1/lake/tables/:ulid', async ({ request }) => {
        sent = (await request.json()) as Wish;
        return HttpResponse.json({ data: makeTable() });
      }),
    );
    open('/lake/one/edit');
    const name = await screen.findByRole('textbox', { name: 'Nome para as pessoas' });
    await userEvent.clear(name);
    await userEvent.type(name, 'Compradores');
    await userEvent.click(screen.getByRole('button', { name: 'Salvar' }));
    await waitFor(() => expect(sent).toMatchObject({ label: 'Compradores', mode: 'changed' }));
    expect(sent?.columns.find((column) => column.name === 'email')?.treatment).toBe('leave_out');
  });
});
