import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, beforeEach, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { LoginPage } from '@/features/auth/LoginPage';
import { useSessionStore } from '@/features/auth/session-store';
import { renderWithProviders } from '@/features/settings/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import { MemberFactor } from '../MemberFactor';
import { OrganizationGate } from '../OrganizationGate';
import { SecondFactorPanel } from '../SecondFactorPanel';
import { SignInRulesPanel } from '../SignInRulesPanel';

const server = setupTestServer();
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

const rules = {
  requireSecondFactor: false,
  withoutSecondFactor: 0,
  allowedIps: [],
  openHours: [],
  timezone: 'America/Sao_Paulo',
  refusePasswords: false,
  signOn: true,
  you: { address: '203.0.113.7', network: '203.0.113.7', proxyUnknown: false },
};

const refuse = (field: string, rule: string) =>
  HttpResponse.json(
    { error: { code: 'validation.failed', message: '', details: { [field]: [rule] } } },
    { status: 422 },
  );
const codes = ['aaaa-bbbb-cccc-dddd', 'eeee-ffff-gggg-hhhh'];

function serveSetup(onConfirm: () => void) {
  server.use(
    http.post('*/api/v1/me/second-factor', async ({ request }) =>
      ((await request.json()) as { currentPassword: string }).currentPassword === 'right'
        ? HttpResponse.json({
            data: { secret: 'ABCDEFGH', uri: 'otpauth://totp/x?secret=ABCDEFGH' },
          })
        : refuse('currentPassword', 'current_password'),
    ),
    http.post('*/api/v1/me/second-factor/confirm', async ({ request }) => {
      if (((await request.json()) as { code: string }).code !== '123456') {
        return refuse('code', 'second_factor');
      }
      onConfirm();
      return HttpResponse.json({ data: { recoveryCodes: codes } });
    }),
  );
}

async function setUp(user: ReturnType<typeof userEvent.setup>) {
  await user.type(await screen.findByLabelText('Senha atual'), 'wrong');
  await user.click(screen.getByRole('button', { name: 'Continuar' }));
  expect(await screen.findByText('A senha atual não confere')).toBeInTheDocument();
  await user.clear(screen.getByLabelText('Senha atual'));
  await user.type(screen.getByLabelText('Senha atual'), 'right');
  await user.click(screen.getByRole('button', { name: 'Continuar' }));
  expect(await screen.findByRole('img', { name: /Código QR/ })).toBeInTheDocument();
  expect(screen.getByText('ABCD EFGH')).toBeInTheDocument();
  await user.type(screen.getByLabelText('Código do aplicativo'), '000000');
  await user.click(screen.getByRole('button', { name: 'Ligar a verificação' }));
  expect(await screen.findByText(/Este código não vale/)).toBeInTheDocument();
  await user.clear(screen.getByLabelText('Código do aplicativo'));
  await user.type(screen.getByLabelText('Código do aplicativo'), '123456');
  await user.click(screen.getByRole('button', { name: 'Ligar a verificação' }));
  expect(await screen.findByText(codes[1]!)).toBeInTheDocument();
}

describe('signing in with a second factor', () => {
  beforeEach(() => {
    useSessionStore.setState({ phase: 'unauthed', user: null, token: null, ended: false });
    server.use(
      http.get('*/api/v1/auth/sso-config', () =>
        HttpResponse.json({ data: { enabled: false, label: 'SSO', saml: [] } }),
      ),
      http.post('*/api/v1/auth/login', () => HttpResponse.json({ data: { challenge: 'half' } })),
    );
  });

  async function password(user: ReturnType<typeof userEvent.setup>) {
    renderWithProviders(<LoginPage />);
    await user.type(screen.getByLabelText('E-mail'), 'ana@example.com');
    await user.type(screen.getByLabelText('Senha'), 'right');
    await user.click(screen.getByRole('button', { name: 'Entrar' }));
    expect(await screen.findByText('Confirme que é você')).toBeInTheDocument();
  }

  it('opens the session only after the code, also with a recovery one', async () => {
    const sent: unknown[] = [];
    server.use(
      http.post('*/api/v1/auth/login/code', async ({ request }) => {
        sent.push(await request.json());
        return sent.length === 1
          ? refuse('code', 'second_factor')
          : HttpResponse.json({
              data: { token: '1|x', user: { ulid: 'A', name: 'Ana', email: 'ana@example.com' } },
            });
      }),
    );
    const user = userEvent.setup();
    await password(user);
    expect(useSessionStore.getState().token).toBeNull();
    await user.type(screen.getByLabelText('Código do aplicativo'), '111111{Enter}');
    expect(await screen.findByText(/Este código não vale/)).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Usar um código de recuperação' }));
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
    await user.type(screen.getByLabelText('Código de recuperação'), 'aaaa-bbbb{Enter}');
    await waitFor(() => expect(useSessionStore.getState().token).toBe('1|x'));
    expect(sent).toEqual([
      { challenge: 'half', code: '111111' },
      { challenge: 'half', code: 'aaaa-bbbb' },
    ]);
  });

  it('asks for the password again when the code comes too late', async () => {
    server.use(
      http.post('*/api/v1/auth/login/code', () =>
        HttpResponse.json(
          { error: { code: 'auth.unauthenticated', message: '' } },
          { status: 401 },
        ),
      ),
    );
    const user = userEvent.setup();
    await password(user);
    await user.type(screen.getByLabelText('Código do aplicativo'), '111111{Enter}');
    expect(await screen.findByText(/O tempo para informar o código acabou/)).toBeInTheDocument();
    expect(screen.getByLabelText('Senha')).toHaveValue('');
  });
});

it('keeps the recovery codes on the screen until the person has them', async () => {
  let on = false;
  serveSetup(() => (on = true));
  server.use(
    http.get('*/api/v1/me/account', () =>
      HttpResponse.json({
        data: {
          method: 'password',
          hasPassword: true,
          canChangePassword: true,
          secondFactor: {
            on,
            since: on ? '2026-12-26T10:00:00+00:00' : null,
            recoveryCodesLeft: 10,
            mine: true,
          },
        },
      }),
    ),
  );
  const user = userEvent.setup();
  renderWithProviders(<SecondFactorPanel />);
  await user.click(await screen.findByRole('button', { name: 'Ligar' }));
  await setUp(user);
  await user.click(screen.getByRole('button', { name: 'Já guardei' }));
  expect(await screen.findByText('10 códigos de recuperação restantes')).toBeInTheDocument();
  expect(screen.queryByText(codes[1]!)).not.toBeInTheDocument();
});

it('shows only the page to turn it on while the organization waits for it', async () => {
  let missing = true;
  serveSetup(() => (missing = false));
  server.use(
    http.get('*/api/v1/auth/me', () =>
      HttpResponse.json({
        data: {
          user: { ulid: 'A', name: 'Ana', email: 'ana@example.com' },
          organizations: [
            {
              ulid: 'O',
              name: 'Acme',
              slug: 'acme',
              role: 'editor',
              current: true,
              secondFactorMissing: missing,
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
  expect(await screen.findByText(/Acme exige um segundo passo/)).toBeInTheDocument();
  expect(screen.queryByText('The studio')).not.toBeInTheDocument();
  await setUp(user);
  expect(screen.queryByText('The studio')).not.toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Já guardei' }));
  expect(await screen.findByText('The studio')).toBeInTheDocument();
});

describe('for administrators', () => {
  it('confirms before keeping members out', async () => {
    const sent: unknown[] = [];
    server.use(
      http.get('*/api/v1/organizations/current/sign-in-rules', () =>
        HttpResponse.json({ data: { ...rules, withoutSecondFactor: 3 } }),
      ),
      http.put('*/api/v1/organizations/current/sign-in-rules', async ({ request }) => {
        sent.push(await request.json());
        return HttpResponse.json({
          data: { ...rules, requireSecondFactor: true, withoutSecondFactor: 3 },
        });
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(<SignInRulesPanel />);
    const toggle = await screen.findByRole('switch', { name: 'Exigir verificação em duas etapas' });
    await user.click(toggle);
    expect(await screen.findByText(/3 membros ainda não ligaram e só verão/)).toBeInTheDocument();
    expect(sent).toEqual([]);
    await user.click(screen.getByRole('button', { name: 'Exigir' }));
    await waitFor(() => expect(sent).toEqual([{ requireSecondFactor: true }]));
    await waitFor(() => expect(toggle).toBeChecked());
  });

  it('says why one cannot be reset', async () => {
    server.use(
      http.get('*/api/v1/organizations/members/LEO/second-factor', () =>
        HttpResponse.json({
          data: {
            on: true,
            mine: true,
            since: '2026-12-26T10:00:00+00:00',
            kept: 'elsewhere',
          },
        }),
      ),
    );
    renderWithProviders(<MemberFactor ulid="LEO" />);
    expect(await screen.findByText(/também está em outra organização/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Zerar a verificação' })).not.toBeInTheDocument();
  });
});
