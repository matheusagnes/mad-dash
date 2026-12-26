import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http, delay } from 'msw';
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { toast } from '@/shared/ui/sonner';
import {
  DASH_ULID,
  filterDef,
  layoutItem,
  makeDashboard,
  makeSnapshot,
  makeVersion,
  versionDetailPayload,
} from '../__tests__/fixtures';
import { renderWithProviders } from '../__tests__/test-utils';
import { useEditorStore } from '../editor-store';
import { PublishBar } from './PublishBar';

const server = setupTestServer();

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

beforeEach(() => {
  useEditorStore.setState({
    dashboardUlid: null,
    draftLayout: null,
    draftTabs: [],
    draftScenarios: undefined,
    activeTabId: null,
    editBackup: null,
  });
});

// Published snapshot: only w1 at the origin, no filters.
const snapshot = makeSnapshot({
  version: 3,
  layout: [layoutItem('w1')],
  filters: [],
  widgets: [{ ulid: 'w1', name: 'Vendas', kind: 'sql' }],
});

// Draft: w1 moved, w2 added, filter country added → 3 changes.
const publishedDashboard = makeDashboard({
  publishedAt: '2026-08-10T12:00:00Z',
  publishedVersion: 3,
  layout: [layoutItem('w1', { x: 6 }), layoutItem('w2', { y: 4 })],
  filters: [filterDef('country')],
});

// Draft identical to the snapshot above → a truly empty diff.
const unchangedDashboard = makeDashboard({
  publishedAt: '2026-08-10T12:00:00Z',
  publishedVersion: 3,
  layout: [layoutItem('w1')],
  filters: [],
});

const library = [
  { ulid: 'w1', name: 'Vendas', kind: 'sql', description: null },
  { ulid: 'w2', name: 'Clientes', kind: 'model', description: null },
];

function useDefaultHandlers() {
  server.use(
    http.get('*/api/v1/dashboards/:ulid/versions/:version', () =>
      HttpResponse.json({ data: versionDetailPayload(snapshot) }),
    ),
    http.get('*/api/v1/widgets', () => HttpResponse.json({ data: library })),
  );
}

describe('PublishBar', () => {
  it('has nothing to publish in a draft with the scenarios that were published', async () => {
    const scenarios = [{ id: 's1', name: 'Melhor caso', values: { region: 'Sul' } }];
    server.use(
      http.get('*/api/v1/dashboards/:ulid/versions/:version', () =>
        HttpResponse.json({
          data: versionDetailPayload({
            ...snapshot,
            layout: { tabs: [], items: [layoutItem('w1')], scenarios },
          }),
        }),
      ),
      http.get('*/api/v1/widgets', () => HttpResponse.json({ data: library })),
    );
    useEditorStore.setState({ draftLayout: [layoutItem('w1')], draftScenarios: scenarios });
    renderWithProviders(
      <PublishBar beforePublish={async () => true} dashboard={unchangedDashboard} />,
    );
    expect(await screen.findByText('Publicado (v3)')).toBeInTheDocument();
  });

  it('shows the unpublished change count and the expandable change list', async () => {
    useDefaultHandlers();
    const user = userEvent.setup();
    renderWithProviders(
      <PublishBar beforePublish={async () => true} dashboard={publishedDashboard} />,
    );

    const trigger = await screen.findByText('3 alterações não publicadas');
    await user.click(trigger);

    const list = await screen.findByTestId('change-list');
    expect(list).toHaveTextContent('Análise adicionada: Clientes');
    expect(list).toHaveTextContent('Análise movida: Vendas');
    expect(list).toHaveTextContent('Filtro adicionado: country');
  });

  // The reported bug: a draft one widget ahead of v3 announced "nothing
  // changed" because the published side of the diff never resolved.
  it('never claims "no changes" while the published snapshot is still loading', async () => {
    server.use(
      http.get('*/api/v1/dashboards/:ulid/versions/:version', async () => {
        await delay('infinite');
        return HttpResponse.json({ data: versionDetailPayload(snapshot) });
      }),
    );
    renderWithProviders(
      <PublishBar beforePublish={async () => true} dashboard={publishedDashboard} />,
    );

    expect(await screen.findByText('Comparando com a versão publicada…')).toBeInTheDocument();
    expect(screen.queryByText(/Publicado \(v/)).not.toBeInTheDocument();
    expect(screen.queryByText(/alterações não publicadas/)).not.toBeInTheDocument();
  });

  it('says the comparison is unavailable when the snapshot request fails', async () => {
    server.use(
      http.get('*/api/v1/dashboards/:ulid/versions/:version', () =>
        HttpResponse.json({ error: { code: 'internal.error', message: 'boom' } }, { status: 500 }),
      ),
    );
    renderWithProviders(
      <PublishBar beforePublish={async () => true} dashboard={publishedDashboard} />,
    );

    expect(
      await screen.findByText('Não foi possível comparar com a versão publicada.'),
    ).toBeInTheDocument();
    expect(screen.queryByText(/Publicado \(v/)).not.toBeInTheDocument();
  });

  it('shows the up-to-date badge once the snapshot resolved and the diff is empty', async () => {
    useDefaultHandlers();
    renderWithProviders(
      <PublishBar beforePublish={async () => true} dashboard={unchangedDashboard} />,
    );

    expect(await screen.findByText('Publicado (v3)')).toBeInTheDocument();
    expect(screen.queryByText(/alteração não publicada/)).not.toBeInTheDocument();
  });

  it('lists a layout-only addition once the snapshot resolved', async () => {
    useDefaultHandlers();
    const user = userEvent.setup();
    // Same geometry as the snapshot, plus one extra widget.
    renderWithProviders(
      <PublishBar
        beforePublish={async () => true}
        dashboard={makeDashboard({
          publishedAt: '2026-08-10T12:00:00Z',
          publishedVersion: 3,
          layout: [layoutItem('w1'), layoutItem('w2', { y: 4 })],
          filters: [],
        })}
      />,
    );

    await user.click(await screen.findByText('1 alteração não publicada'));
    expect(await screen.findByTestId('change-list')).toHaveTextContent(
      'Análise adicionada: Clientes',
    );
  });

  it('shows "Nunca publicado" when there is no published version', () => {
    renderWithProviders(
      <PublishBar
        beforePublish={async () => true}
        dashboard={makeDashboard({ layout: [layoutItem('w1')] })}
      />,
    );
    expect(screen.getByText('Nunca publicado')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Publicar/ })).toBeEnabled();
  });

  it('publishes through the modal with the optional note', async () => {
    useDefaultHandlers();
    let publishBody: Record<string, unknown> | null = null;
    server.use(
      http.post('*/api/v1/dashboards/:ulid/publish', async ({ request, params }) => {
        publishBody = (await request.json()) as Record<string, unknown>;
        expect(params.ulid).toBe(DASH_ULID);
        return HttpResponse.json({
          data: makeVersion({ version: 4, current: true, notes: 'ajustes' }),
          meta: {},
        });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(
      <PublishBar beforePublish={async () => true} dashboard={publishedDashboard} />,
    );

    await user.click(screen.getByRole('button', { name: /Publicar/ }));
    const dialog = await screen.findByRole('dialog');
    expect(dialog).toHaveTextContent('Publicar dashboard');
    // read-only change list inside the modal
    expect(dialog).toHaveTextContent('Análise adicionada');

    await user.type(screen.getByLabelText('Nota (opcional)'), 'ajustes');
    await user.click(within(dialog).getByRole('button', { name: 'Publicar' }));

    await waitFor(() => expect(publishBody).toEqual({ notes: 'ajustes' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
  });

  it('shows the deduped toast variant when nothing changed since the last version', async () => {
    useDefaultHandlers();
    server.use(
      http.post('*/api/v1/dashboards/:ulid/publish', () =>
        HttpResponse.json({
          data: makeVersion({ version: 3, current: true }),
          meta: { deduped: true },
        }),
      ),
    );
    const info = vi.spyOn(toast, 'info');

    const user = userEvent.setup();
    renderWithProviders(
      <PublishBar beforePublish={async () => true} dashboard={publishedDashboard} />,
    );

    await user.click(screen.getByRole('button', { name: /Publicar/ }));
    const dialog = await screen.findByRole('dialog');
    await user.click(within(dialog).getByRole('button', { name: 'Publicar' }));

    await waitFor(() => expect(info).toHaveBeenCalledWith('Nada mudou desde a última versão.'));
    info.mockRestore();
  });
});

// A published snapshot is IMMUTABLE, so right after tabs shipped the diff is
// almost always "legacy list vs tabbed document". Neither side may crash, and
// neither may invent changes that did not happen.
describe('PublishBar — mixed layout shapes', () => {
  it('compares a legacy snapshot against a tabbed draft without inventing changes', async () => {
    useDefaultHandlers();
    // Same single widget, now written in the current document shape.
    const tabbedDashboard = makeDashboard({
      publishedAt: '2026-08-10T12:00:00Z',
      publishedVersion: 3,
      layout: { tabs: [], items: [layoutItem('w1')] },
      filters: [],
    });

    renderWithProviders(
      <PublishBar beforePublish={async () => true} dashboard={tabbedDashboard} />,
    );

    expect(await screen.findByText(/Publicado \(v3\)/)).toBeInTheDocument();
  });

  it('reads the tab bar from the STORE, not just the fetched document', async () => {
    useDefaultHandlers();
    // The editor is mid-edit: items live in the store together with the tabs
    // the user just created. Reading only `draftLayout` would report every
    // tab as removed.
    useEditorStore.setState({
      dashboardUlid: DASH_ULID,
      draftLayout: [layoutItem('w1')],
      draftTabs: [],
      activeTabId: null,
    });

    renderWithProviders(
      <PublishBar beforePublish={async () => true} dashboard={unchangedDashboard} />,
    );

    expect(await screen.findByText(/Publicado \(v3\)/)).toBeInTheDocument();
  });

  it('counts a new tab as a change', async () => {
    useDefaultHandlers();
    useEditorStore.setState({
      dashboardUlid: DASH_ULID,
      draftLayout: [layoutItem('w1', { tabId: 't1' })],
      draftTabs: [{ id: 't1', title: 'Visão geral' }],
      activeTabId: 't1',
    });

    renderWithProviders(
      <PublishBar beforePublish={async () => true} dashboard={unchangedDashboard} />,
    );

    // tab_added + widget_moved (the item is now pinned to a tab).
    expect(await screen.findByText('2 alterações não publicadas')).toBeInTheDocument();
  });
});
