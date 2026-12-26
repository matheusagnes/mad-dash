import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it } from 'vitest';
import { MemoryRouter, Route, Routes } from 'react-router';
import i18n from '@/app/i18n';
import { organizationKeys } from '@/features/organizations/queries';
import { makeMembership } from '@/features/settings/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import {
  DASH_ULID,
  layoutItem,
  makeDashboard,
  makeSnapshot,
  makeVersion,
  versionDetailPayload,
} from '../__tests__/fixtures';
import '../__tests__/test-utils'; // ResizeObserver stub side-effect
import { DashboardVersionsPage } from './DashboardVersionsPage';

const server = setupTestServer();

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

const versions = [
  makeVersion({ version: 3, current: true, notes: 'Big release', createdBy: { name: 'Ana' } }),
  makeVersion({ version: 2, source: 'rollback', createdBy: { name: 'Bruno' } }),
  makeVersion({ version: 1 }),
];

// v1 → v2 adds w2 ("Clientes"): the compare change list shows exactly that.
const snapshots: Record<string, ReturnType<typeof makeSnapshot>> = {
  '1': makeSnapshot({
    version: 1,
    layout: [layoutItem('w1')],
    widgets: [{ ulid: 'w1', name: 'Vendas', kind: 'sql' }],
  }),
  '2': makeSnapshot({
    version: 2,
    layout: [layoutItem('w1'), layoutItem('w2', { y: 4 })],
    widgets: [
      { ulid: 'w1', name: 'Vendas', kind: 'sql' },
      { ulid: 'w2', name: 'Clientes', kind: 'model' },
    ],
  }),
  '3': makeSnapshot({ version: 3 }),
};

function useDefaultHandlers() {
  server.use(
    http.get('*/api/v1/dashboards/:ulid', () => HttpResponse.json({ data: makeDashboard() })),
    http.get('*/api/v1/dashboards/:ulid/versions', () => HttpResponse.json({ data: versions })),
    http.get('*/api/v1/dashboards/:ulid/versions/:version', ({ params }) =>
      HttpResponse.json({ data: versionDetailPayload(snapshots[params.version as string]) }),
    ),
  );
}

function renderPage(
  route = `/dashboards/${DASH_ULID}/versions`,
  role: 'owner' | 'viewer' = 'owner',
) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  queryClient.setQueryData(organizationKeys.membership(), makeMembership(role));
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter initialEntries={[route]}>
        <Routes>
          <Route path="/dashboards/:ulid/versions" element={<DashboardVersionsPage />} />
          <Route path="/dashboards/:ulid" element={<div>VIEW-PAGE</div>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe('DashboardVersionsPage', () => {
  it('lets a viewer compare published history without offering a rollback', async () => {
    useDefaultHandlers();
    renderPage(`/dashboards/${DASH_ULID}/versions`, 'viewer');
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: /#2/ }));
    expect(await screen.findByTestId('change-list')).toHaveTextContent(
      'Análise adicionada: Clientes',
    );
    expect(screen.queryByRole('button', { name: 'Restaurar' })).not.toBeInTheDocument();
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
  });

  it('renders the reverse-chronological version list with badges', async () => {
    useDefaultHandlers();
    renderPage();

    expect(await screen.findByText('#3')).toBeInTheDocument();
    expect(screen.getByText('#2')).toBeInTheDocument();
    expect(screen.getByText('#1')).toBeInTheDocument();

    // current pin only on #3
    expect(screen.getByText('Atual')).toBeInTheDocument();
    // notes + authors ("Ana" wrote #3 and #1, "Bruno" the rollback)
    expect(screen.getByText('Big release')).toBeInTheDocument();
    expect(screen.getAllByText('Ana')).toHaveLength(2);
    expect(screen.getByText('Bruno')).toBeInTheDocument();
    // compare pane starts with the hint
    expect(
      screen.getByText('Selecione uma versão à esquerda para ver as mudanças.'),
    ).toBeInTheDocument();
  });

  it('compares the selected version against the previous one (change list + ghost canvas)', async () => {
    useDefaultHandlers();
    const user = userEvent.setup();
    renderPage(`/dashboards/${DASH_ULID}/versions`);

    await user.click(await screen.findByRole('button', { name: /#2/ }));

    expect(await screen.findByText('Mudanças da versão #2')).toBeInTheDocument();
    expect(screen.getByText('em relação à versão #1')).toBeInTheDocument();

    const list = await screen.findByTestId('change-list');
    expect(list).toHaveTextContent('Análise adicionada: Clientes');

    // ghost mini-canvas: one layout-only card per widget, with names
    const cards = screen.getAllByTestId('ghost-card');
    expect(cards).toHaveLength(2);
    expect(cards.map((c) => c.textContent)).toEqual(['Vendas', 'Clientes']);
  });

  // Version snapshots are immutable: a version published before tabs/text
  // cards shipped keeps its legacy layout forever, and one published after
  // carries the document. The compare pane must draw both.
  it('draws a ghost canvas for a TABBED snapshot, text cards included', async () => {
    server.use(
      http.get('*/api/v1/dashboards/:ulid', () => HttpResponse.json({ data: makeDashboard() })),
      http.get('*/api/v1/dashboards/:ulid/versions', () => HttpResponse.json({ data: versions })),
      http.get('*/api/v1/dashboards/:ulid/versions/:version', ({ params }) => {
        if (params.version !== '2') {
          return HttpResponse.json({ data: versionDetailPayload(snapshots['1']) });
        }
        return HttpResponse.json({
          data: versionDetailPayload(
            makeSnapshot({
              version: 2,
              layout: {
                tabs: [{ id: 'ov', title: 'Visão geral' }],
                items: [
                  { ...layoutItem('w1'), tabId: 'ov' },
                  {
                    kind: 'text',
                    id: 'n1',
                    x: 0,
                    y: 4,
                    w: 12,
                    h: 2,
                    text: '## Receita',
                    variant: 'heading',
                    tabId: 'ov',
                  },
                ],
              },
              widgets: [{ ulid: 'w1', name: 'Vendas', kind: 'sql' }],
            }),
          ),
        });
      }),
    );

    const user = userEvent.setup();
    renderPage(`/dashboards/${DASH_ULID}/versions`);
    await user.click(await screen.findByRole('button', { name: /#2/ }));

    const cards = await screen.findAllByTestId('ghost-card');
    // Every tab is flattened into the preview: the widget AND the note.
    expect(cards.map((c) => c.textContent)).toEqual(['Vendas', 'Receita']);

    const list = await screen.findByTestId('change-list');
    expect(list).toHaveTextContent('Aba adicionada: Visão geral');
    expect(list).toHaveTextContent('Texto adicionado: Receita');
  });

  it('rolls back with the explicit copy and lands on the dashboard', async () => {
    useDefaultHandlers();
    let rollbackCalled = false;
    server.use(
      http.post('*/api/v1/dashboards/:ulid/versions/2/rollback', () => {
        rollbackCalled = true;
        return HttpResponse.json({
          data: makeVersion({ version: 4, source: 'rollback', current: true }),
        });
      }),
    );

    const user = userEvent.setup();
    renderPage();

    // #3 is current (no rollback button) → the first Restaurar belongs to #2.
    const rollbackButtons = await screen.findAllByRole('button', { name: 'Restaurar' });
    expect(rollbackButtons).toHaveLength(2);
    await user.click(rollbackButtons[0]);

    const dialog = await screen.findByRole('alertdialog');
    expect(dialog).toHaveTextContent('Restaurar a versão #2?');
    expect(dialog).toHaveTextContent('Restaurar a versão #2 cria uma nova versão. Nada é apagado.');

    await user.click(within(dialog).getByRole('button', { name: 'Restaurar' }));

    await waitFor(() => expect(rollbackCalled).toBe(true));
    expect(await screen.findByText('VIEW-PAGE')).toBeInTheDocument();
  });
});
