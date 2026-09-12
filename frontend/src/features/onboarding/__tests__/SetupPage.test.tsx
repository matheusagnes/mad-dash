/**
 * The first-run flow, end to end in jsdom.
 *
 * What is worth pinning here is the PROMISES the screen makes: it opens
 * itself exactly once (so the prompt never comes back), the sample-data
 * button loads a real workspace and moves the checklist on, "gerar um
 * dashboard automaticamente" calls the X-ray endpoint the browse feature owns
 * (never a reimplementation) and lands on the dashboard, and every step is
 * skippable without lying about what was done.
 */
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { SetupPage } from '../pages/SetupPage';
import { makeSnapshot, renderWithProviders } from './test-utils';
import type { OnboardingSnapshot } from '../types';

const DASH_ULID = '01J0XRAY000000000000DASH01';

let snapshot: OnboardingSnapshot;
const startCalls = vi.fn();
const stepCalls = vi.fn();
const xrayBodies = vi.fn();
const sampleBodies = vi.fn();

const server = setupTestServer(
  http.get('*/api/v1/auth/me', () =>
    HttpResponse.json({ data: { organizations: [{ current: true, role: 'owner' }] } }),
  ),
  http.post('*/api/v1/onboarding/intent', async ({ request }) => {
    const { intent } = (await request.json()) as Pick<OnboardingSnapshot, 'intent'>;
    snapshot = { ...snapshot, intent };
    return HttpResponse.json({ data: snapshot });
  }),
  http.get('*/api/v1/onboarding', () => HttpResponse.json({ data: snapshot })),
  http.post('*/api/v1/onboarding/start', () => {
    startCalls();
    snapshot = { ...snapshot, startedAt: '2026-08-19T10:00:00Z', shouldPrompt: false };
    return HttpResponse.json({ data: snapshot });
  }),
  http.post('*/api/v1/onboarding/steps/:step', ({ params }) => {
    stepCalls(params.step);
    return HttpResponse.json({ data: snapshot });
  }),
  http.post('*/api/v1/onboarding/skip', () => {
    snapshot = { ...snapshot, skippedAt: '2026-08-19T10:00:00Z', shouldPrompt: false };
    return HttpResponse.json({ data: snapshot });
  }),
  http.post('*/api/v1/onboarding/sample-data', async ({ request }) => {
    sampleBodies(await request.json());
    snapshot = makeSnapshot({
      startedAt: '2026-08-19T10:00:00Z',
      shouldPrompt: false,
      steps: { connect: '2026-08-19T10:00:00Z', dashboard: null, invite: null },
      done: { connect: true, dashboard: true, invite: false },
      nextStep: 'dashboard',
      facts: {
        hasDataSource: true,
        hasModel: true,
        hasDashboard: true,
        hasPublishedDashboard: true,
        sampleData: true,
        sampleDashboard: DASH_ULID,
        sampleModel: '01J0MODEL0000000000000SALE',
        memberCount: 1,
      },
    });
    return HttpResponse.json({
      data: {
        dataSource: { ulid: '01J0DS0000000000000000DEMO', name: 'Demo Sales (SQLite)' },
        dataset: { ulid: '01J0MODEL0000000000000SALE', name: 'Sales' },
        dashboard: { ulid: DASH_ULID, name: 'Sales Demo' },
        created: true,
      },
    });
  }),
  // The X-ray target lookups the page does to decide what it can generate.
  http.get('*/api/v1/datasets', () => HttpResponse.json({ data: [] })),
  http.get('*/api/v1/browse/tables', () =>
    HttpResponse.json({ data: [], meta: { page: 1, perPage: 25, total: 0 } }),
  ),
  http.post('*/api/v1/browse/xray', async ({ request }) => {
    xrayBodies(await request.json());
    return HttpResponse.json(
      { data: { ulid: DASH_ULID }, meta: { xray: { widgets: [], datasetGenerated: true } } },
      { status: 201 },
    );
  }),
);

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

beforeEach(() => {
  snapshot = makeSnapshot();
  startCalls.mockClear();
  stepCalls.mockClear();
  xrayBodies.mockClear();
  sampleBodies.mockClear();
});

describe('SetupPage', () => {
  it('waits for the initial start response before saving a preference', async () => {
    let release!: () => void;
    const pending = new Promise<void>((resolve) => {
      release = resolve;
    });
    server.use(
      http.post('*/api/v1/onboarding/start', async () => {
        await pending;
        snapshot = { ...snapshot, startedAt: '2026-09-09T12:00:00Z' };
        return HttpResponse.json({ data: snapshot });
      }),
    );
    renderWithProviders(<SetupPage />);
    const radio = await screen.findByRole('radio', { name: 'Acompanhar meu negócio' });
    try {
      expect(radio).toBeDisabled();
    } finally {
      release();
    }
    await waitFor(() => expect(radio).toBeEnabled());
    await userEvent.setup().click(radio);
    await waitFor(() => expect(snapshot.intent).toBe('business'));
    expect(radio).toBeChecked();
  });

  it('offers optional intent choices, persists the suggestion, and keeps progress unchanged', async () => {
    const user = userEvent.setup();
    const view = renderWithProviders(<SetupPage />);
    const business = await screen.findByRole('radio', { name: 'Acompanhar meu negócio' });
    expect(business).not.toBeChecked();
    expect(screen.getByRole('radio', { name: 'Entregar no meu sistema' })).not.toBeChecked();
    await user.click(business);
    expect(await screen.findByRole('link', { name: 'Escolher um kit de negócio' })).toHaveAttribute(
      'href',
      '/kits',
    );
    await user.click(screen.getByRole('radio', { name: 'Entregar no meu sistema' }));
    expect(
      await screen.findByRole('link', { name: 'Abrir assistente de integração' }),
    ).toHaveAttribute('href', '/settings/integrations');
    expect(
      screen.queryByRole('link', { name: 'Escolher um kit de negócio' }),
    ).not.toBeInTheDocument();
    expect(screen.getByRole('progressbar')).toHaveAttribute('aria-valuenow', '0');
    expect(stepCalls).not.toHaveBeenCalled();
    expect(sampleBodies).not.toHaveBeenCalled();
    view.unmount();
    renderWithProviders(<SetupPage />);
    expect(await screen.findByRole('radio', { name: 'Entregar no meu sistema' })).toBeChecked();
    await user.click(screen.getByRole('button', { name: 'Decidir depois' }));
    await waitFor(() =>
      expect(screen.getByRole('radio', { name: 'Entregar no meu sistema' })).not.toBeChecked(),
    );
    expect(screen.getByRole('link', { name: /Conectar um banco/ })).toBeInTheDocument();
  });

  it('keeps the last saved intent on failure and permits a retry', async () => {
    snapshot = makeSnapshot({ intent: 'business' });
    let fail = true;
    server.use(
      http.post('*/api/v1/onboarding/intent', () => {
        if (fail)
          return HttpResponse.json(
            { error: { code: 'failed', message: 'Failed' } },
            { status: 500 },
          );
        snapshot = { ...snapshot, intent: 'embed' };
        return HttpResponse.json({ data: snapshot });
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(<SetupPage />);
    await user.click(await screen.findByRole('radio', { name: 'Entregar no meu sistema' }));
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Não foi possível salvar sua preferência',
    );
    expect(screen.getByRole('radio', { name: 'Acompanhar meu negócio' })).toBeChecked();
    fail = false;
    await user.click(screen.getByRole('radio', { name: 'Entregar no meu sistema' }));
    await waitFor(() =>
      expect(screen.getByRole('radio', { name: 'Entregar no meu sistema' })).toBeChecked(),
    );
  });

  it('lets viewers choose an intent without offering editor-only actions', async () => {
    server.use(
      http.get('*/api/v1/auth/me', () =>
        HttpResponse.json({ data: { organizations: [{ current: true, role: 'viewer' }] } }),
      ),
    );
    const user = userEvent.setup();
    renderWithProviders(<SetupPage />);
    await user.click(await screen.findByRole('radio', { name: 'Entregar no meu sistema' }));
    expect(
      await screen.findByText(/Criar kits e configurar integrações exige acesso de editor/),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole('link', { name: 'Abrir assistente de integração' }),
    ).not.toBeInTheDocument();
  });

  it('shows the three steps with the first one open', async () => {
    renderWithProviders(<SetupPage />);

    // Only the current step exposes its actions.
    expect(await screen.findByRole('link', { name: /Conectar um banco/ })).toBeInTheDocument();
    expect(screen.getByText('Conecte seus dados')).toBeInTheDocument();
    expect(screen.getByText('Gere seu primeiro dashboard')).toBeInTheDocument();
    expect(screen.getByText('Chame o time')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Gerar um dashboard/ })).not.toBeInTheDocument();
  });

  it('marks the flow as started exactly once, so the prompt never returns', async () => {
    renderWithProviders(<SetupPage />);

    await waitFor(() => expect(startCalls).toHaveBeenCalledTimes(1));
    // A re-render (the snapshot write-back) must not fire a second start.
    await new Promise((resolve) => setTimeout(resolve, 30));
    expect(startCalls).toHaveBeenCalledTimes(1);
  });

  it('does not re-start a flow that was already opened', async () => {
    snapshot = makeSnapshot({ startedAt: '2026-08-18T09:00:00Z', shouldPrompt: false });
    renderWithProviders(<SetupPage />);

    await screen.findByText('Conecte seus dados');
    await new Promise((resolve) => setTimeout(resolve, 30));
    expect(startCalls).not.toHaveBeenCalled();
  });

  it('opens the ready business dashboard without asking for another generation', async () => {
    renderWithProviders(<SetupPage />);
    await userEvent
      .setup()
      .click(await screen.findByRole('button', { name: /Carregar dados de exemplo/ }));
    await waitFor(() =>
      expect(screen.getByTestId('path')).toHaveTextContent(`/dashboards/${DASH_ULID}`),
    );
    expect(sampleBodies).toHaveBeenCalledWith({ profile: 'business', locale: 'pt-BR' });
    expect(xrayBodies).not.toHaveBeenCalled();
    expect(stepCalls).not.toHaveBeenCalled();
  });

  it('offers to reopen the example and follows the existing dashboard returned by the server', async () => {
    snapshot = makeSnapshot({
      facts: { ...makeSnapshot().facts, sampleData: true, hasDataSource: true },
      done: { connect: true, dashboard: false, invite: false },
      nextStep: 'dashboard',
    });
    server.use(
      http.post('*/api/v1/onboarding/sample-data', () =>
        HttpResponse.json({
          data: {
            dataSource: { ulid: 'source', name: 'My source' },
            dataset: { ulid: 'model', name: 'My model' },
            dashboard: { ulid: 'existing-dashboard', name: 'My edited example' },
            created: false,
          },
        }),
      ),
    );
    renderWithProviders(<SetupPage />);
    const user = userEvent.setup();
    await user.click(await screen.findByRole('button', { name: 'Fazer de novo' }));
    await user.click(screen.getByRole('button', { name: 'Abrir o painel de exemplo' }));
    await waitFor(() =>
      expect(screen.getByTestId('path')).toHaveTextContent('/dashboards/existing-dashboard'),
    );
    expect(xrayBodies).not.toHaveBeenCalled();
  });

  it('stays on setup when sample installation fails and permits another attempt', async () => {
    server.use(
      http.post('*/api/v1/onboarding/sample-data', () =>
        HttpResponse.json(
          {
            error: { code: 'datasource.invalid', message: 'SQLite is disabled.' },
          },
          { status: 422 },
        ),
      ),
    );
    renderWithProviders(<SetupPage />);
    const button = await screen.findByRole('button', { name: /Carregar dados de exemplo/ });
    await userEvent.setup().click(button);
    await waitFor(() => expect(button).toBeEnabled());
    expect(screen.getByTestId('path')).toHaveTextContent('/primeiros-passos');
    expect(xrayBodies).not.toHaveBeenCalled();
  });

  it('requires an explicit source choice and generates from that model', async () => {
    server.use(
      http.get('*/api/v1/datasets', () =>
        HttpResponse.json({
          data: [
            {
              ulid: '01J0MODEL0000000000000SALE',
              name: 'Sales',
              slug: 'sales',
              description: null,
              status: 'active',
              definition: { primary: 'o', tables: [], joins: [], fields: [], metrics: [] },
              dataSource: { ulid: '01J0DS0000000000000000DEMO', name: 'Demo', engine: 'sqlite' },
              updatedAt: null,
            },
          ],
        }),
      ),
    );
    snapshot = makeSnapshot({
      done: { connect: true, dashboard: false, invite: false },
      nextStep: 'dashboard',
      facts: { ...makeSnapshot().facts, hasDataSource: true, hasModel: true, sampleData: true },
    });

    const user = userEvent.setup();
    renderWithProviders(<SetupPage />);

    expect(
      await screen.findByRole('button', { name: /Gerar um dashboard automaticamente/ }),
    ).toBeDisabled();
    await screen.findByRole('option', { name: 'Sales · Demo' });
    await user.selectOptions(
      screen.getByLabelText('Dados deste dashboard'),
      'model:01J0MODEL0000000000000SALE',
    );
    await user.click(
      await screen.findByRole('button', { name: /Gerar um dashboard automaticamente/ }),
    );

    await waitFor(() => expect(xrayBodies).toHaveBeenCalledTimes(1));
    expect(xrayBodies.mock.calls[0][0]).toMatchObject({ dataset: '01J0MODEL0000000000000SALE' });
    // The naming vocabulary travels in the reader's language, as the API expects.
    expect(xrayBodies.mock.calls[0][0]).toHaveProperty('labels.kpis');

    await waitFor(() => expect(screen.getByTestId('path')).toHaveTextContent(DASH_ULID));
    expect(stepCalls).toHaveBeenCalledWith('dashboard');
  });

  it('lets a user upload CSV directly from the first step', async () => {
    renderWithProviders(<SetupPage />);
    await userEvent
      .setup()
      .click(await screen.findByRole('button', { name: 'Enviar planilha CSV ou XLSX' }));
    expect(screen.getByRole('dialog', { name: 'Enviar planilha' })).toBeInTheDocument();
  });

  it('generates from the chosen table instead of the first indexed table', async () => {
    server.use(
      http.get('*/api/v1/browse/tables', () =>
        HttpResponse.json({
          data: ['audit_logs', 'sales'].map((name) => ({
            name,
            dataSource: { ulid: 'source-2', name: 'ERP', engine: 'sqlite' },
            matchedColumns: [],
          })),
          meta: { page: 1, perPage: 25, total: 2 },
        }),
      ),
    );
    snapshot = makeSnapshot({
      done: { connect: true, dashboard: false, invite: false },
      nextStep: 'dashboard',
    });
    const user = userEvent.setup();
    renderWithProviders(<SetupPage />);
    await screen.findByRole('option', { name: 'sales · ERP' });
    await user.selectOptions(
      screen.getByLabelText('Dados deste dashboard'),
      JSON.stringify(['source-2', 'sales']),
    );
    await user.click(screen.getByRole('button', { name: /Gerar um dashboard automaticamente/ }));
    await waitFor(() => expect(xrayBodies).toHaveBeenCalledTimes(1));
    expect(xrayBodies.mock.calls[0][0]).toMatchObject({ datasource: 'source-2', table: 'sales' });
  });

  it('refuses to generate while there is nothing to generate from', async () => {
    snapshot = makeSnapshot({
      done: { connect: true, dashboard: false, invite: false },
      nextStep: 'dashboard',
    });
    renderWithProviders(<SetupPage />);

    const button = await screen.findByRole('button', {
      name: /Gerar um dashboard automaticamente/,
    });
    expect(button).toBeDisabled();
    expect(screen.getByText(/Conecte um banco/)).toBeInTheDocument();
  });

  it('skips without claiming anything was done, and leaves for the dashboards', async () => {
    const user = userEvent.setup();
    renderWithProviders(<SetupPage />);

    await user.click(await screen.findByRole('button', { name: 'Pular por agora' }));

    await waitFor(() => expect(screen.getByTestId('path')).toHaveTextContent('/dashboards'));
    expect(snapshot.skippedAt).not.toBeNull();
    expect(snapshot.completedAt).toBeNull();
  });

  it('reports progress for assistive technology as well as for the eye', async () => {
    snapshot = makeSnapshot({
      done: { connect: true, dashboard: true, invite: false },
      nextStep: 'invite',
      requiredDone: true,
    });
    renderWithProviders(<SetupPage />);

    const bar = await screen.findByRole('progressbar');
    await waitFor(() => expect(bar).toHaveAttribute('aria-valuenow', '2'));
    expect(bar).toHaveAttribute('aria-valuemax', '3');
  });

  it('does not tick a step just because its link was clicked', async () => {
    // The bug this pins: opening the connection form (or the members screen)
    // used to RECORD the step, so a workspace with nothing in it read
    // "2 de 3" right above a card telling the user to connect a database.
    const user = userEvent.setup();
    renderWithProviders(<SetupPage />);

    await user.click(await screen.findByRole('link', { name: /Conectar um banco/ }));
    await waitFor(() => expect(screen.getByTestId('path')).toHaveTextContent('/connections/new'));

    expect(stepCalls).not.toHaveBeenCalled();
    expect(await screen.findByRole('progressbar')).toHaveAttribute('aria-valuenow', '0');
  });

  it('ticks a step the workspace actually satisfies, whoever did the work', async () => {
    // …and the other half of the contract: a connection built by hand outside
    // the flow ticks step 1 with no click at all.
    snapshot = makeSnapshot({
      facts: { ...makeSnapshot().facts, hasDataSource: true },
      done: { connect: true, dashboard: false, invite: false },
      nextStep: 'dashboard',
    });
    renderWithProviders(<SetupPage />);

    const bar = await screen.findByRole('progressbar');
    await waitFor(() => expect(bar).toHaveAttribute('aria-valuenow', '1'));
    expect(stepCalls).not.toHaveBeenCalled();
  });

  it('lets a finished user out through a real link instead of a dead end', async () => {
    snapshot = makeSnapshot({
      done: { connect: true, dashboard: true, invite: false },
      nextStep: 'invite',
      requiredDone: true,
    });
    renderWithProviders(<SetupPage />);

    expect(await screen.findByRole('link', { name: 'Ver meus dashboards' })).toHaveAttribute(
      'href',
      '/dashboards',
    );
  });
});
