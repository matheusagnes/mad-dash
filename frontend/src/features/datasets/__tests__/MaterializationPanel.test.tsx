/**
 * Models › Materialização — the freshness badge above all.
 *
 * A materialized model answers from a COPY, so the panel's contract is that it
 * never lets the reader mistake a copy for live data: three distinct states
 * (live / "Dados de HH:MM" / stale) and a failure that is shown next to the
 * data it did not replace, never swallowed.
 */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import type { ReactElement } from 'react';
import { MemoryRouter } from 'react-router';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { MaterializationPanel } from '../components/MaterializationPanel';
import type { MaterializationState } from '../materialization';

const server = setupTestServer();

const ULID = '01j0000000000000000000ds01';
const SHOW = `*/api/v1/datasets/${ULID}/materialization`;
const REFRESH = `*/api/v1/datasets/${ULID}/materialize`;

function renderPanel(ui: ReactElement) {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });

  return render(
    <QueryClientProvider client={queryClient}>
      <MemoryRouter>{ui}</MemoryRouter>
    </QueryClientProvider>,
  );
}

function makeState(overrides: Partial<MaterializationState> = {}): MaterializationState {
  return {
    mode: 'off',
    schedule: null,
    lastRunAt: null,
    lastRowCount: null,
    status: 'idle',
    error: null,
    fresh: false,
    maxAgeS: 86400,
    ...overrides,
  };
}

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

describe('MaterializationPanel', () => {
  it('explains current row access and omits global statistics and controls', async () => {
    server.use(
      http.get(SHOW, () =>
        HttpResponse.json({
          data: makeState({ detailsRestricted: true, mode: 'table', lastRowCount: null }),
        }),
      ),
    );
    renderPanel(<MaterializationPanel datasetUlid={ULID} />);
    expect(await screen.findByRole('status')).toHaveTextContent('consultas usam a origem');
    expect(screen.queryByRole('combobox')).not.toBeInTheDocument();
    expect(screen.queryByRole('button')).not.toBeInTheDocument();
  });
  it('says "dados ao vivo" while the model is not materialized', async () => {
    server.use(http.get(SHOW, () => HttpResponse.json({ data: makeState() })));

    renderPanel(<MaterializationPanel datasetUlid={ULID} />);

    expect(await screen.findByText('Dados ao vivo')).toBeInTheDocument();
  });

  it('names the instant the copy was produced when it is fresh', async () => {
    server.use(
      http.get(SHOW, () =>
        HttpResponse.json({
          data: makeState({
            mode: 'table',
            schedule: { kind: 'daily', hour: 5, weekday: null, monthday: null, timezone: 'UTC' },
            lastRunAt: '2026-08-18T09:30:00Z',
            lastRowCount: 1200,
            status: 'ok',
            fresh: true,
          }),
        }),
      ),
    );

    renderPanel(<MaterializationPanel datasetUlid={ULID} />);

    expect(await screen.findByText(/^Dados de /)).toBeInTheDocument();
    expect(screen.getByText('1200 linha(s) na última execução.')).toBeInTheDocument();
  });

  it('marks the copy stale instead of claiming it is current', async () => {
    server.use(
      http.get(SHOW, () =>
        HttpResponse.json({
          data: makeState({
            mode: 'table',
            schedule: { kind: 'daily', hour: 5, weekday: null, monthday: null, timezone: 'UTC' },
            lastRunAt: '2026-08-01T09:30:00Z',
            status: 'ok',
            fresh: false,
          }),
        }),
      ),
    );

    renderPanel(<MaterializationPanel datasetUlid={ULID} />);

    // Past the age limit the router stops using the table — the badge must
    // not keep saying "Dados de …" as if it were still in play.
    expect(await screen.findByText(/^Desatualizado desde /)).toBeInTheDocument();
  });

  it('shows the last failure verbatim', async () => {
    server.use(
      http.get(SHOW, () =>
        HttpResponse.json({
          data: makeState({
            mode: 'table',
            schedule: { kind: 'daily', hour: 5, weekday: null, monthday: null, timezone: 'UTC' },
            lastRunAt: '2026-08-18T09:30:00Z',
            status: 'error',
            error: 'no such table: orders',
            fresh: false,
          }),
        }),
      ),
    );

    renderPanel(<MaterializationPanel datasetUlid={ULID} />);

    expect(await screen.findByRole('alert')).toHaveTextContent('no such table: orders');
  });

  it('posts the cadence when persistence is switched on', async () => {
    const body = vi.fn();
    server.use(
      http.get(SHOW, () => HttpResponse.json({ data: makeState() })),
      http.put(SHOW, async ({ request }) => {
        body(await request.json());
        return HttpResponse.json({ data: makeState({ mode: 'table' }) });
      }),
    );

    renderPanel(<MaterializationPanel datasetUlid={ULID} />);

    await userEvent.selectOptions(await screen.findByLabelText('Modo'), 'table');
    await userEvent.selectOptions(screen.getByLabelText('Frequência'), 'monthly');
    await userEvent.click(screen.getByRole('button', { name: 'Salvar materialização' }));

    await waitFor(() =>
      expect(body).toHaveBeenCalledWith(
        expect.objectContaining({
          mode: 'table',
          schedule: expect.objectContaining({ kind: 'monthly', monthday: 1, weekday: null }),
        }),
      ),
    );
  });

  it('refreshes on demand and reports the new row count', async () => {
    server.use(
      http.get(SHOW, () =>
        HttpResponse.json({
          data: makeState({
            mode: 'table',
            schedule: { kind: 'daily', hour: 5, weekday: null, monthday: null, timezone: 'UTC' },
            lastRunAt: '2026-08-18T09:30:00Z',
            lastRowCount: 10,
            status: 'ok',
            fresh: true,
          }),
        }),
      ),
      http.post(REFRESH, () =>
        HttpResponse.json({
          data: makeState({
            mode: 'table',
            schedule: { kind: 'daily', hour: 5, weekday: null, monthday: null, timezone: 'UTC' },
            lastRunAt: '2026-08-18T10:00:00Z',
            lastRowCount: 42,
            status: 'ok',
            fresh: true,
          }),
        }),
      ),
    );

    renderPanel(<MaterializationPanel datasetUlid={ULID} />);

    await userEvent.click(await screen.findByRole('button', { name: /Atualizar agora/ }));

    expect(await screen.findByText('42 linha(s) na última execução.')).toBeInTheDocument();
  });

  it('renders nothing before the model has been saved', () => {
    const { container } = renderPanel(<MaterializationPanel datasetUlid="" />);

    expect(container).toBeEmptyDOMElement();
  });
});
