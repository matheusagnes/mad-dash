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

const server = setupTestServer(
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
  http.post('*/api/v1/onboarding/sample-data', () => {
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
});

describe('SetupPage', () => {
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

  it('loads the sample data and advances to the dashboard step', async () => {
    const user = userEvent.setup();
    renderWithProviders(<SetupPage />);

    await user.click(await screen.findByRole('button', { name: /Carregar dados de exemplo/ }));

    // Step 2 takes over: its action appears, step 1 reads as done.
    expect(
      await screen.findByRole('button', { name: /Gerar um dashboard automaticamente/ }),
    ).toBeInTheDocument();
    expect(screen.getAllByText('Concluído').length).toBeGreaterThan(0);
  });

  it('says the sample is already there instead of pretending to install it twice', async () => {
    snapshot = makeSnapshot({
      facts: { ...makeSnapshot().facts, sampleData: true, hasDataSource: true },
      done: { connect: true, dashboard: false, invite: false },
      nextStep: 'dashboard',
    });
    renderWithProviders(<SetupPage />);

    // Step 1 is done, so it collapses — reopening it offers a RELOAD.
    await userEvent.setup().click(await screen.findByRole('button', { name: 'Fazer de novo' }));
    expect(
      screen.getByRole('button', { name: /Recarregar os dados de exemplo/ }),
    ).toBeInTheDocument();
  });

  it('calls the X-ray endpoint with the first model and lands on the dashboard', async () => {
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
