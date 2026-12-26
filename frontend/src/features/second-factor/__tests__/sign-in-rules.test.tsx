import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, beforeEach, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { renderWithProviders } from '@/features/settings/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import type { SignInRules, SignInRulesChange } from '../api';
import { OrganizationGate } from '../OrganizationGate';
import { SignInRulesPanel } from '../SignInRulesPanel';

const server = setupTestServer();
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

const PATH = '*/api/v1/organizations/current/sign-in-rules';
let rules: SignInRules;
let sent: SignInRulesChange[];

const refuse = (field: string, rule: string) =>
  HttpResponse.json(
    { error: { code: 'validation.failed', message: '', details: { [field]: [rule] } } },
    { status: 422 },
  );

beforeEach(() => {
  sent = [];
  rules = {
    requireSecondFactor: false,
    withoutSecondFactor: 0,
    allowedIps: [],
    openHours: [],
    timezone: 'America/Sao_Paulo',
    refusePasswords: false,
    signOn: true,
    you: { address: '2001:db8::7', network: '2001:db8::/64', proxyUnknown: false },
  };
  server.use(
    http.get(PATH, () => HttpResponse.json({ data: rules })),
    http.put(PATH, async ({ request }) => {
      const change = (await request.json()) as SignInRulesChange;
      sent.push(change);
      if (change.allowedIps?.includes('office')) return refuse('allowedIps.1', 'network');
      if (change.allowedIps?.length === 1 && change.allowedIps[0] === '203.0.113.0/24') {
        return refuse('allowedIps', 'own_address:2001:db8::7');
      }
      if (change.refusePasswords) return refuse('refusePasswords', 'own_session');
      rules = { ...rules, ...change };
      return HttpResponse.json({ data: rules });
    }),
  );
});

describe('the networks', () => {
  it('take the one of the administrator together with the first', async () => {
    const user = userEvent.setup();
    renderWithProviders(<SignInRulesPanel />);
    const field = await screen.findByLabelText('Endereço ou rede');
    await user.type(field, 'office{Enter}');
    expect(await screen.findByText(/Use um endereço, como/)).toBeInTheDocument();
    await user.clear(field);
    await user.type(field, '203.0.113.0/24{Enter}');
    await waitFor(() =>
      expect(sent.at(-1)).toEqual({ allowedIps: ['2001:db8::/64', '203.0.113.0/24'] }),
    );
    expect(await screen.findByText('203.0.113.0/24')).toBeInTheDocument();
    expect(field).toHaveValue('');

    await user.click(screen.getByRole('button', { name: 'Remover 2001:db8::/64' }));
    expect(await screen.findByText(/ou você ficaria de fora/)).toBeInTheDocument();
    expect(screen.getByText('2001:db8::/64')).toBeInTheDocument();
  });

  it('warn about a proxy that nobody configured', async () => {
    rules.you = { address: '10.0.0.2', network: '10.0.0.2', proxyUnknown: true };
    renderWithProviders(<SignInRulesPanel />);
    expect(await screen.findByText(/MD_TRUSTED_PROXIES/)).toBeInTheDocument();
  });
});

it('sets the hours of the week', async () => {
  const user = userEvent.setup();
  renderWithProviders(<SignInRulesPanel />);
  await user.click(await screen.findByRole('button', { name: 'Definir um horário' }));
  const period = within(screen.getByRole('group', { name: 'Período 1' }));
  expect(period.getByRole('button', { name: 'sábado' })).toHaveAttribute('aria-pressed', 'false');
  await user.click(period.getByRole('button', { name: 'sábado' }));
  await user.click(period.getByRole('button', { name: 'segunda-feira' }));
  await user.clear(period.getByLabelText('Das'));
  await user.type(period.getByLabelText('Das'), '22:00');
  expect(period.getByText('Termina no dia seguinte.')).toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Salvar o horário' }));
  await waitFor(() =>
    expect(sent).toEqual([{ openHours: [{ days: [2, 3, 4, 5, 6], from: '22:00', to: '18:00' }] }]),
  );
  await waitFor(() =>
    expect(screen.queryByRole('button', { name: 'Salvar o horário' })).not.toBeInTheDocument(),
  );
});

describe('only signing in through the company', () => {
  it('waits for a company provider', async () => {
    rules.signOn = false;
    renderWithProviders(<SignInRulesPanel />);
    expect(await screen.findByRole('switch', { name: 'Só entrar pela empresa' })).toBeDisabled();
    expect(screen.getByRole('link', { name: 'Configure antes o login único (SSO).' })).toBeInTheDocument();
  });

  it('says why somebody cannot turn it on', async () => {
    const user = userEvent.setup();
    renderWithProviders(<SignInRulesPanel />);
    const toggle = await screen.findByRole('switch', { name: 'Só entrar pela empresa' });
    await user.click(toggle);
    await waitFor(() => expect(sent).toEqual([{ refusePasswords: true }]));
    expect(toggle).not.toBeChecked();
  });
});

it.each([
  ['auth.network_refused', 'Esta rede não é permitida', 'Tentar novamente'],
  ['auth.outside_hours', 'Fechado neste horário', 'Tentar novamente'],
  ['auth.sso_required', 'Entre pela empresa', 'Sair e entrar pela empresa'],
])('explains %s in place of the studio', async (refusedBy, title, action) => {
  let refused = true;
  server.use(
    http.get('*/api/v1/auth/me', () =>
      HttpResponse.json({
        data: {
          user: { ulid: 'U', name: 'Bia', email: 'bia@example.com' },
          organizations: [
            {
              ulid: 'O',
              name: 'Acme',
              slug: 'acme',
              role: 'editor',
              current: true,
              ...(refused ? { refusedBy } : {}),
            },
          ],
        },
      }),
    ),
  );
  const user = userEvent.setup();
  renderWithProviders(
    <OrganizationGate>
      <p>The studio</p>
    </OrganizationGate>,
  );
  expect(await screen.findByRole('heading', { name: title })).toBeInTheDocument();
  expect(screen.queryByText('The studio')).not.toBeInTheDocument();
  const button = screen.getByRole('button', { name: action });
  if (refusedBy === 'auth.sso_required') return;
  refused = false;
  await user.click(button);
  expect(await screen.findByText('The studio')).toBeInTheDocument();
});
