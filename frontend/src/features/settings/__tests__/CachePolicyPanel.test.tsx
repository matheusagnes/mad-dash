/**
 * Settings › Cache: the organization default, and the two things this UI
 * exists to prevent —
 *
 *  - an editor unable to tell "nothing is set here" from "nothing is cached";
 *  - an inherited policy that renders as an empty form.
 *
 * So the effective-policy badge is asserted in both directions (inherited and
 * set here), and "Herdar" is asserted to send `{policy: null}` while "Sem
 * cache" sends `{mode: 'off'}` — the distinction the whole precedence chain
 * rests on.
 */
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { CachePolicyPanel } from '../components/CachePolicyPanel';
import { DashboardCacheModal } from '../components/DashboardCacheModal';
import type { CachePolicy, CachePolicyState } from '../types';
import { makeMembership, renderWithProviders } from './test-utils';

const server = setupTestServer();

const ME = '*/api/v1/auth/me';
const ORGANIZATION = '*/api/v1/cache/organization';
const DASHBOARD = '*/api/v1/cache/dashboards/:ulid';
const WARM = '*/api/v1/cache/dashboards/:ulid/warm';

function policy(overrides: Partial<CachePolicy> = {}): CachePolicy {
  return { mode: 'ttl', ttlS: 60, schedule: null, source: 'default', ...overrides };
}

function state(overrides: Partial<CachePolicyState> = {}): CachePolicyState {
  return { policy: null, effective: policy(), ...overrides };
}

function baseHandlers({
  role = 'admin' as 'admin' | 'viewer',
  current = state(),
} = {}) {
  server.use(
    http.get(ME, () => HttpResponse.json({ data: makeMembership(role) })),
    http.get(ORGANIZATION, () => HttpResponse.json({ data: current })),
  );
}

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

describe('CachePolicyPanel', () => {
  it('shows the effective policy and says it was inherited', async () => {
    baseHandlers({
      current: state({
        policy: null,
        effective: policy({ ttlS: 600, source: 'default' }),
      }),
    });

    renderWithProviders(<CachePolicyPanel />);

    expect(await screen.findByText('guardar por 600s')).toBeInTheDocument();
    // The badge names the level, so nobody has to guess where 600s came from.
    expect(screen.getByText('herdada: padrão do servidor')).toBeInTheDocument();
  });

  it('says when the policy was set at this very level', async () => {
    baseHandlers({
      current: state({
        policy: policy({ ttlS: 900, source: 'organization' }),
        effective: policy({ ttlS: 900, source: 'organization' }),
      }),
    });

    renderWithProviders(<CachePolicyPanel />);

    expect(await screen.findByText('definida aqui')).toBeInTheDocument();
  });

  it('explains what each mode actually does', async () => {
    baseHandlers();
    renderWithProviders(<CachePolicyPanel />);

    const mode = await screen.findByLabelText('Modo');

    await userEvent.selectOptions(mode, 'scheduled');
    expect(
      screen.getByText(/O resultado guardado é servido até o aquecimento agendado/),
    ).toBeInTheDocument();

    await userEvent.selectOptions(mode, 'off');
    expect(screen.getByText(/Toda visita executa a consulta no banco/)).toBeInTheDocument();
  });

  it('sends {mode: off} for "sem cache" — not a cleared policy', async () => {
    baseHandlers();
    const body = vi.fn();
    server.use(
      http.put(ORGANIZATION, async ({ request }) => {
        body(await request.json());
        return HttpResponse.json({ data: state({ policy: policy({ mode: 'off', ttlS: 0 }) }) });
      }),
    );

    renderWithProviders(<CachePolicyPanel />);

    await userEvent.selectOptions(await screen.findByLabelText('Modo'), 'off');
    await userEvent.click(screen.getByRole('button', { name: 'Salvar' }));

    await waitFor(() => expect(body).toHaveBeenCalledWith({ policy: { mode: 'off' } }));
  });

  it('sends a null policy for "herdar" — clearing the level', async () => {
    baseHandlers({
      current: state({ policy: policy({ mode: 'off', ttlS: 0, source: 'organization' }) }),
    });
    const body = vi.fn();
    server.use(
      http.put(ORGANIZATION, async ({ request }) => {
        body(await request.json());
        return HttpResponse.json({ data: state() });
      }),
    );

    renderWithProviders(<CachePolicyPanel />);

    await userEvent.selectOptions(await screen.findByLabelText('Modo'), 'inherit');
    await userEvent.click(screen.getByRole('button', { name: 'Salvar' }));

    await waitFor(() => expect(body).toHaveBeenCalledWith({ policy: null }));
  });

  it('sends the cadence with a scheduled policy', async () => {
    baseHandlers();
    const body = vi.fn();
    server.use(
      http.put(ORGANIZATION, async ({ request }) => {
        body(await request.json());
        return HttpResponse.json({ data: state() });
      }),
    );

    renderWithProviders(<CachePolicyPanel />);

    await userEvent.selectOptions(await screen.findByLabelText('Modo'), 'scheduled');
    await userEvent.selectOptions(screen.getByLabelText('Frequência'), 'weekly');
    await userEvent.selectOptions(screen.getByLabelText('Dia da semana'), '3');
    await userEvent.click(screen.getByRole('button', { name: 'Salvar' }));

    await waitFor(() =>
      expect(body).toHaveBeenCalledWith(
        expect.objectContaining({
          policy: expect.objectContaining({
            mode: 'scheduled',
            schedule: expect.objectContaining({ kind: 'weekly', weekday: 3, monthday: null }),
          }),
        }),
      ),
    );
  });

  it('shows a non-admin the effective policy read-only', async () => {
    baseHandlers({ role: 'viewer', current: state({ effective: policy({ ttlS: 120 }) }) });

    renderWithProviders(<CachePolicyPanel />);

    expect(await screen.findByText('guardar por 120s')).toBeInTheDocument();
    // Reading is fine; the form is not offered.
    expect(screen.queryByLabelText('Modo')).not.toBeInTheDocument();
    expect(
      screen.getByText('Só administradores podem alterar o padrão da organização.'),
    ).toBeInTheDocument();
  });

  it('surfaces the server refusal instead of swallowing it', async () => {
    baseHandlers();
    server.use(
      http.put(ORGANIZATION, () =>
        HttpResponse.json(
          { error: { code: 'cache.policy_invalid', message: 'nope' } },
          { status: 422 },
        ),
      ),
    );

    renderWithProviders(<CachePolicyPanel />);

    await userEvent.selectOptions(await screen.findByLabelText('Modo'), 'off');
    await userEvent.click(screen.getByRole('button', { name: 'Salvar' }));

    expect(await screen.findByRole('alert')).toBeInTheDocument();
  });
});

describe('DashboardCacheModal', () => {
  const DASH = '01J0000000000000000000DSH1';

  it('warms the dashboard on demand and reports the counts', async () => {
    server.use(
      http.get(ME, () => HttpResponse.json({ data: makeMembership('admin') })),
      http.get(DASHBOARD, () =>
        HttpResponse.json({
          data: { ...state({ effective: policy({ ttlS: 300 }) }), warmedAt: null },
        }),
      ),
      http.post(WARM, () =>
        HttpResponse.json({
          data: {
            widgets: 5,
            warmed: 4,
            failed: 1,
            skipped: 0,
            durationMs: 900,
            warmedAt: '2026-08-18T09:00:00Z',
          },
        }),
      ),
    );

    renderWithProviders(
      <DashboardCacheModal open onOpenChange={() => {}} dashboardUlid={DASH} />,
    );

    expect(await screen.findByText('Ainda não foi aquecido.')).toBeInTheDocument();

    await userEvent.click(screen.getByRole('button', { name: /Aquecer agora/ }));

    // Honest reporting: four of five, one failed — not "done".
    expect(await screen.findByText('4 de 5 aquecidas, 1 com falha.')).toBeInTheDocument();
  });
});
