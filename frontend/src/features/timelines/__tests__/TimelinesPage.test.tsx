// The management screen: the empty state that teaches, the create flow, and
// the one distinction the copy has to make clear — archive keeps, delete
// trashes.

import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import type { ReactElement } from 'react';
import { MemoryRouter } from 'react-router';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { TimelinesPage } from '../pages/TimelinesPage';
import type { Timeline } from '../types';

// jsdom has no ResizeObserver / pointer capture; Radix dialogs expect both.
class ResizeObserverStub {
  observe() {}
  unobserve() {}
  disconnect() {}
}
globalThis.ResizeObserver ??= ResizeObserverStub as unknown as typeof ResizeObserver;

const TIMELINE: Timeline = {
  ulid: '01jd00000000000000000tl01',
  name: 'Releases',
  description: 'Cada subida de versão',
  icon: 'rocket',
  color: 'var(--c-2)',
  archived: false,
  scope: 'org',
  dashboard: null,
  dataset: null,
  eventsCount: 3,
  createdAt: '2026-08-16T10:00:00+00:00',
  updatedAt: '2026-08-16T10:00:00+00:00',
};

/** The page reads the caller's role from /auth/me (useCurrentRole). */
const membershipHandler = http.get('*/api/v1/auth/me', () =>
  HttpResponse.json({
    data: {
      user: { ulid: 'user-1', name: 'Ana', email: 'ana@example.com' },
      organizations: [{ ulid: 'org-1', name: 'Acme', slug: 'acme', role: 'owner', current: true }],
    },
  }),
);

function renderPage(ui: ReactElement) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter>{ui}</MemoryRouter>
    </QueryClientProvider>,
  );
}

const server = setupTestServer(membershipHandler);

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

describe('TimelinesPage', () => {
  it('teaches what a timeline is when there are none', async () => {
    server.use(http.get('*/api/v1/timelines', () => HttpResponse.json({ data: [] })));

    renderPage(<TimelinesPage />);

    expect(await screen.findByText('Nenhuma linha do tempo ainda')).toBeInTheDocument();
    // The empty state carries the WHY, not just the what.
    expect(screen.getByText(/A receita caiu no dia 14/)).toBeInTheDocument();
    // …and a cheaper second move than "create one now".
    expect(screen.getByRole('link', { name: 'Primeiros passos' })).toHaveAttribute(
      'href',
      '/getting-started',
    );
  });

  it('offers a way out of a search that matched nothing', async () => {
    // A bare "nada encontrado" is a dead end: the filter that hid everything
    // is still on, and nothing on screen says how to clear it.
    const user = userEvent.setup();
    server.use(http.get('*/api/v1/timelines', () => HttpResponse.json({ data: [] })));

    renderPage(<TimelinesPage />);

    await user.type(await screen.findByPlaceholderText('Buscar linha do tempo'), 'zzz');

    expect(await screen.findByText('Nada encontrado com essa busca')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Limpar busca' }));

    expect(await screen.findByText('Nenhuma linha do tempo ainda')).toBeInTheDocument();
  });

  it('lists timelines with their event count and scope', async () => {
    server.use(
      http.get('*/api/v1/timelines', () =>
        HttpResponse.json({
          data: [
            TIMELINE,
            {
              ...TIMELINE,
              ulid: '01jd00000000000000000tl02',
              name: 'Campanhas',
              archived: true,
              eventsCount: 0,
              dashboard: { ulid: 'd1', name: 'Vendas' },
              scope: 'dashboard',
            },
          ],
        }),
      ),
    );

    renderPage(<TimelinesPage />);

    expect(await screen.findByText('Releases')).toBeInTheDocument();
    expect(screen.getByText('3 eventos')).toBeInTheDocument();
    expect(screen.getByText('Arquivada')).toBeInTheDocument();
    expect(screen.getByText('Só em Vendas')).toBeInTheDocument();
  });

  it('creates a timeline from the header action', async () => {
    const user = userEvent.setup();
    let created: Record<string, unknown> | null = null;

    server.use(
      http.get('*/api/v1/timelines', () => HttpResponse.json({ data: [] })),
      http.get('*/api/v1/dashboards', () => HttpResponse.json({ data: [] })),
      http.post('*/api/v1/timelines', async ({ request }) => {
        created = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json({ data: TIMELINE }, { status: 201 });
      }),
    );

    renderPage(<TimelinesPage />);

    // Two triggers on purpose (header + empty state); the header one is first.
    await user.click((await screen.findAllByRole('button', { name: 'Nova linha do tempo' }))[0]);
    await user.type(await screen.findByLabelText('Nome'), 'Releases');
    await user.click(screen.getByRole('button', { name: 'Criar' }));

    await waitFor(() => expect(created).not.toBeNull());
    expect(created).toMatchObject({ name: 'Releases' });
  });

  it('expands a row to show its events, and only then fetches them', async () => {
    const user = userEvent.setup();
    let eventCalls = 0;

    server.use(
      http.get('*/api/v1/timelines/events', () => {
        eventCalls++;
        return HttpResponse.json({
          data: [
            {
              ulid: '01jd0000000000000000ev01',
              timeline: { ulid: TIMELINE.ulid, name: 'Releases' },
              title: 'v4.2 no ar',
              description: null,
              icon: null,
              color: null,
              allDay: true,
              at: '2026-08-14',
              atUtc: null,
              createdAt: null,
              updatedAt: null,
            },
          ],
        });
      }),
      http.get('*/api/v1/timelines', () => HttpResponse.json({ data: [TIMELINE] })),
    );

    renderPage(<TimelinesPage />);

    await screen.findByText('Releases');
    // A page of twenty timelines must not be twenty event queries on load.
    expect(eventCalls).toBe(0);

    await user.click(screen.getByRole('button', { name: 'Ver eventos' }));

    expect(await screen.findByText('v4.2 no ar')).toBeInTheDocument();
    expect(eventCalls).toBe(1);
  });

  it('shares a timeline with everybody, and tells its numbers only when somebody asks', async () => {
    const user = userEvent.setup();
    const sent: Record<string, unknown>[] = [];
    let link: Record<string, unknown> | null = null;
    server.use(
      http.get('*/api/v1/timelines', () => HttpResponse.json({ data: [TIMELINE] })),
      http.get('*/api/v1/customers', () => HttpResponse.json({ data: [] })),
      http.get('*/api/v1/timelines/:ulid/links', () =>
        HttpResponse.json({ data: link ? [link] : [] }),
      ),
      http.post('*/api/v1/timelines/:ulid/links/public', async ({ request }) => {
        const terms = (await request.json()) as Record<string, unknown>;
        sent.push(terms);
        link = {
          widget: null,
          customer: null,
          token: 'x',
          url: 'https://bi.example.com/p/timeline/x',
          hasPassword: false,
          lastDay: null,
          over: false,
          visits: 0,
          lastVisitedAt: null,
          enabled: true,
          ...link,
          ...terms,
        };
        return HttpResponse.json({ data: link }, { status: 201 });
      }),
    );

    renderPage(<TimelinesPage />);
    await user.click(await screen.findByRole('button', { name: 'Compartilhar' }));
    await user.click(await screen.findByRole('button', { name: 'Criar link público' }));

    expect(await screen.findByLabelText('URL pública')).toHaveValue(
      'https://bi.example.com/p/timeline/x',
    );
    expect(sent).toEqual([{ numbers: false }]);
    expect(screen.queryByText('Visitantes podem baixar')).not.toBeInTheDocument();
    await user.click(screen.getByRole('switch', { name: 'Mostrar os números' }));
    await waitFor(() => expect(sent[1]).toEqual({ numbers: true }));
    await waitFor(() =>
      expect(screen.getByRole('switch', { name: 'Mostrar os números' })).toBeChecked(),
    );
  });

  it('gives what a site needs to show a timeline, for one customer at a time', async () => {
    const user = userEvent.setup();
    const sent: unknown[] = [];
    let sites = ['https://one.example.com'];
    let tokens = [
      {
        jti: '01JTOKEN000000000000000001',
        subject: 'cliente-42',
        customer: null,
        numbers: true,
        expiresAt: '2027-01-31T10:00:00Z',
      },
    ];
    server.use(
      http.get('*/api/v1/timelines', () => HttpResponse.json({ data: [TIMELINE] })),
      http.get('*/api/v1/customers', () =>
        HttpResponse.json({ data: [{ ulid: 'C1', name: 'Kilo', archivedAt: null }] }),
      ),
      http.get('*/api/v1/timelines/:ulid/links', () => HttpResponse.json({ data: [] })),
      http.get('*/api/v1/timelines/:ulid/embed/sites', () =>
        HttpResponse.json({ data: { embedOrigins: sites } }),
      ),
      http.put('*/api/v1/timelines/:ulid/embed/sites', async ({ request }) => {
        sites = ((await request.json()) as { embedOrigins: string[] }).embedOrigins;
        return HttpResponse.json({ data: { embedOrigins: sites } });
      }),
      http.get('*/api/v1/embed-tokens', ({ request }) =>
        HttpResponse.json({
          data: new URL(request.url).searchParams.get('timeline') === TIMELINE.ulid ? tokens : [],
        }),
      ),
      http.post('*/api/v1/timelines/:ulid/embed/token', async ({ request }) => {
        sent.push(await request.json());
        return HttpResponse.json({ data: { token: 'tok-1', expiresIn: 3600 } }, { status: 201 });
      }),
      http.delete('*/api/v1/embed-tokens/:jti', () => {
        tokens = [];
        return new HttpResponse(null, { status: 204 });
      }),
    );

    renderPage(<TimelinesPage />);
    await user.click(await screen.findByRole('button', { name: 'Compartilhar' }));
    await user.click(await screen.findByRole('tab', { name: 'Incorporar' }));
    await user.click(await screen.findByRole('switch', { name: 'Mostrar os números' }));
    await user.click(screen.getByRole('button', { name: 'Gerar token' }));
    const snippet = await screen.findByLabelText('Snippet para o site hospedeiro');
    expect((snippet as HTMLTextAreaElement).value).toContain(`timeline="${TIMELINE.ulid}"`);
    expect((snippet as HTMLTextAreaElement).value).toContain(
      `/api/v1/timelines/${TIMELINE.ulid}/embed/token`,
    );
    expect(sent).toEqual([{ ttl: 3600, numbers: true }]);

    await user.type(screen.getByLabelText('Nova origem'), 'https://two.example.com/{Enter}');
    await screen.findByRole('button', { name: 'Remover origem https://two.example.com' });
    expect(sites).toEqual(['https://one.example.com', 'https://two.example.com']);

    expect(await screen.findByText('cliente-42')).toBeInTheDocument();
    expect(screen.getByText('com números')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: /Revogar token/ }));
    expect(await screen.findByText('Nenhum token ativo.')).toBeInTheDocument();

    // What was made for anybody is not there to be copied for a customer.
    await user.selectOptions(await screen.findByRole('combobox', { name: 'Para qual cliente' }), 'Kilo');
    expect(screen.queryByLabelText('Snippet para o site hospedeiro')).not.toBeInTheDocument();
  });
});
