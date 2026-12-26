/**
 * Models › Pré-agregações — the panel's three promises.
 *
 * It SUGGESTS what the dashboards already ask for (and creates nothing until
 * someone says so), it EXPLAINS what each pre-aggregation stores and which
 * questions it can answer, and it is HONEST about age: "dados de HH:MM" while
 * the numbers are being used, a visible stale state once they are not.
 */
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import type { ReactElement } from 'react';
import { MemoryRouter } from 'react-router';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { RollupPanel } from '../components/RollupPanel';
import type { Rollup, RollupSuggestion } from '../rollups';
import { makeDataset, makeDefinition } from './fixtures';

const server = setupTestServer();

const ULID = '01j0000000000000000000ds01';
const LIST = `*/api/v1/datasets/${ULID}/rollups`;
const DATASET = `*/api/v1/datasets/${ULID}`;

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

function makeRollup(overrides: Partial<Rollup> = {}): Rollup {
  return {
    ulid: '01j0000000000000000000ru01',
    name: 'Receita mensal',
    definition: {
      dimensions: ['country'],
      timeDimension: { field: 'created_at', grain: 'month' },
      metrics: ['revenue'],
      filters: [],
    },
    schedule: { kind: 'daily', hour: 4, weekday: null, monthday: null, timezone: 'UTC' },
    status: 'ok',
    lastRunAt: '2026-08-18T09:30:00Z',
    rowCount: 412,
    error: null,
    fresh: true,
    ...overrides,
  };
}

function makeSuggestion(overrides: Partial<RollupSuggestion> = {}): RollupSuggestion {
  return {
    definition: {
      dimensions: ['country'],
      timeDimension: { field: 'created_at', grain: 'month' },
      metrics: ['revenue'],
      filters: [],
    },
    widgets: [{ ulid: 'w1', name: 'Receita' }],
    widgetCount: 3,
    renderCount: 128,
    dimensionLabels: ['Country'],
    metricLabels: ['Revenue'],
    timeLabel: 'Criado em',
    grain: 'month',
    ...overrides,
  };
}

/** The dataset the form's pickers are built from. */
function serveDataset() {
  const definition = makeDefinition({
    fields: [
      ...makeDefinition().fields,
      {
        name: 'created_at',
        label: 'Criado em',
        type: 'date',
        table: 'orders',
        column: 'created_at',
      },
    ],
    metrics: [
      { name: 'revenue', label: 'Revenue', agg: 'sum', field: 'total' },
      { name: 'buyers', label: 'Buyers', agg: 'countDistinct', field: 'country' },
    ],
  });

  return http.get(DATASET, () =>
    HttpResponse.json({ data: makeDataset({ ulid: ULID, definition }) }),
  );
}

function serveList(rollups: Rollup[] = [], suggestions: RollupSuggestion[] = []) {
  return http.get(LIST, () => HttpResponse.json({ data: rollups, meta: { suggestions } }));
}

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

describe('RollupPanel', () => {
  it('explains restricted acceleration without offering creation or suggestions', async () => {
    server.use(
      http.get(DATASET, () => HttpResponse.json({ data: makeDataset() })),
      http.get(LIST, () =>
        HttpResponse.json({ data: [], meta: { suggestions: [], detailsRestricted: true } }),
      ),
    );
    renderPanel(<RollupPanel datasetUlid={ULID} />);
    expect(await screen.findByRole('status')).toHaveTextContent('consultas usam a origem');
    expect(screen.queryByRole('button')).not.toBeInTheDocument();
  });
  it('explains the empty state instead of showing an empty list', async () => {
    server.use(serveDataset(), serveList());

    renderPanel(<RollupPanel datasetUlid={ULID} />);

    expect(await screen.findByText(/Nenhuma pré-agregação ainda/)).toBeInTheDocument();
  });

  it('names the instant a stored pre-aggregation was built', async () => {
    server.use(serveDataset(), serveList([makeRollup()]));

    renderPanel(<RollupPanel datasetUlid={ULID} />);

    expect(await screen.findByText('Receita mensal')).toBeInTheDocument();
    // What it stores, in words: metrics by time grain and dimensions.
    expect(screen.getByText(/Revenue por Criado em \(mês\), Country/)).toBeInTheDocument();
    expect(screen.getByRole('status')).toHaveTextContent(/Dados de/);
  });

  it('says so out loud when the stored numbers stopped being used', async () => {
    server.use(serveDataset(), serveList([makeRollup({ fresh: false })]));

    renderPanel(<RollupPanel datasetUlid={ULID} />);

    expect(await screen.findByRole('status')).toHaveTextContent(/Desatualizada desde/);
  });

  it('says WHY a stored pre-aggregation is not answering anything', async () => {
    // The matcher always knew; nothing said it out loud, so an author whose
    // chart still scanned the fact table had to guess.
    server.use(
      serveDataset(),
      serveList([makeRollup({ usage: { matches: 0, reason: 'dimension_missing' } })]),
    );

    renderPanel(<RollupPanel datasetUlid={ULID} />);

    expect(await screen.findByText(/Não usada pelas consultas atuais porque/)).toBeInTheDocument();
    expect(screen.getByText(/um campo que ela não guarda/)).toBeInTheDocument();
  });

  it('translates an unknown reason instead of printing the wire string', async () => {
    // An older studio against a newer server must not show `zorp_exploded`.
    server.use(
      serveDataset(),
      serveList([makeRollup({ usage: { matches: 0, reason: 'zorp_exploded' } })]),
    );

    renderPanel(<RollupPanel datasetUlid={ULID} />);

    expect(await screen.findByText(/esta versão do estúdio ainda não conhece/)).toBeInTheDocument();
    expect(screen.queryByText(/zorp_exploded/)).toBeNull();
  });

  it('stays quiet about a pre-aggregation that is answering queries', async () => {
    server.use(serveDataset(), serveList([makeRollup({ usage: { matches: 2, reason: null } })]));

    renderPanel(<RollupPanel datasetUlid={ULID} />);

    expect(await screen.findByText('Respondendo 2 consultas deste modelo.')).toBeInTheDocument();
    expect(screen.queryByText(/Não usada pelas consultas atuais/)).toBeNull();
  });

  it('says nothing at all when there is nothing to answer yet', async () => {
    // Zero matches with no reason is "no queries on this model", not a
    // refusal — accusing it of a shape problem would be a lie.
    server.use(serveDataset(), serveList([makeRollup({ usage: { matches: 0, reason: null } })]));

    renderPanel(<RollupPanel datasetUlid={ULID} />);

    expect(await screen.findByText('Receita mensal')).toBeInTheDocument();
    expect(screen.queryByText(/Não usada pelas consultas atuais/)).toBeNull();
    expect(screen.queryByText(/Respondendo/)).toBeNull();
  });

  it('shows a failed rebuild next to the data it did not replace', async () => {
    server.use(
      serveDataset(),
      serveList([makeRollup({ status: 'error', error: 'The query failed to execute.' })]),
    );

    renderPanel(<RollupPanel datasetUlid={ULID} />);

    expect(await screen.findByRole('alert')).toHaveTextContent('The query failed to execute.');
  });

  it('turns recorded usage into one sentence and creates nothing until it is saved', async () => {
    const user = userEvent.setup();
    const created = vi.fn();
    server.use(
      serveDataset(),
      serveList([], [makeSuggestion()]),
      http.post(LIST, async ({ request }) => {
        created(await request.json());

        return HttpResponse.json({ data: makeRollup() }, { status: 201 });
      }),
    );

    renderPanel(<RollupPanel datasetUlid={ULID} />);

    expect(
      await screen.findByText(/3 análises consultam Revenue por Criado em \(mês\), Country/),
    ).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'Criar' }));

    // Accepting a suggestion OPENS the form, pre-filled — it never creates
    // anything on its own.
    expect(created).not.toHaveBeenCalled();
    const name = await screen.findByLabelText('Nome');
    expect(screen.getByLabelText('Revenue')).toBeChecked();
    expect(screen.getByLabelText('Country')).toBeChecked();

    await user.type(name, 'Receita mensal');
    await user.click(screen.getByRole('button', { name: 'Salvar' }));

    await waitFor(() => expect(created).toHaveBeenCalledTimes(1));
    expect(created.mock.calls[0][0]).toMatchObject({
      name: 'Receita mensal',
      definition: {
        dimensions: ['country'],
        timeDimension: { field: 'created_at', grain: 'month' },
        metrics: ['revenue'],
      },
    });
  });

  it('refuses to offer a metric no pre-aggregation could store', async () => {
    const user = userEvent.setup();
    server.use(serveDataset(), serveList());

    renderPanel(<RollupPanel datasetUlid={ULID} />);

    await user.click(await screen.findByRole('button', { name: /Nova pré-agregação/ }));

    // A distinct count is shown and disabled, with the reason next to it —
    // hiding it would leave the editor wondering where the metric went.
    expect(screen.getByLabelText('Buyers')).toBeDisabled();
    expect(screen.getByText(/contagem distinta não pode ser pré-agregada/)).toBeInTheDocument();
  });

  it('says which questions a grain can answer', async () => {
    const user = userEvent.setup();
    server.use(serveDataset(), serveList());

    renderPanel(<RollupPanel datasetUlid={ULID} />);

    await user.click(await screen.findByRole('button', { name: /Nova pré-agregação/ }));
    await user.selectOptions(screen.getByLabelText('Campo de data'), 'created_at');

    // Default grain is month: month, quarter and year — never day.
    expect(screen.getByText(/Responde consultas por: mês, trimestre, ano/)).toBeInTheDocument();

    await user.selectOptions(screen.getByLabelText('Granularidade'), 'day');
    expect(
      screen.getByText(/Responde consultas por: dia, semana, mês, trimestre, ano/),
    ).toBeInTheDocument();
  });

  it('rebuilds one pre-aggregation on demand', async () => {
    const user = userEvent.setup();
    const refreshed = vi.fn();
    server.use(
      serveDataset(),
      serveList([makeRollup()]),
      http.post(`${LIST}/01j0000000000000000000ru01/refresh`, () => {
        refreshed();

        return HttpResponse.json({ data: makeRollup({ rowCount: 500 }) });
      }),
    );

    renderPanel(<RollupPanel datasetUlid={ULID} />);

    const row = (await screen.findByText('Receita mensal')).closest('li') as HTMLElement;
    await user.click(within(row).getByRole('button', { name: /Atualizar agora/ }));

    await waitFor(() => expect(refreshed).toHaveBeenCalledTimes(1));
  });
});
