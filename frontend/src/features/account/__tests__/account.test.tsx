import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { renderWithProviders } from '@/features/settings/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import { AccountPanels } from '../AccountPanels';
import { MemberSessionsDialog } from '../MemberSessionsDialog';
import { SignInsPanel } from '../SignInsPanel';

const server = setupTestServer();
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

const session = (id: number, device: string | null, current = false) => ({
  id,
  method: 'password',
  device,
  ipAddress: '203.0.113.7',
  createdAt: '2026-12-20T10:00:00+00:00',
  lastUsedAt: '2026-12-26T10:00:00+00:00',
  current,
});

function serve({ canChangePassword = true, hasPassword = true } = {}) {
  let commentEmails = true;
  let sessions = [
    session(1, 'Chrome, Windows', true),
    session(2, 'Firefox, Linux'),
    session(3, null),
  ];
  server.use(
    http.get('*/api/v1/auth/sso-config', () =>
      HttpResponse.json({ data: { enabled: false, label: 'SSO', passwordMin: 12 } }),
    ),
    http.get('*/api/v1/me/account', () =>
      HttpResponse.json({
        data: {
          method: canChangePassword ? 'password' : 'saml',
          hasPassword,
          canChangePassword,
          secondFactor: { on: false, since: null, recoveryCodesLeft: 0 },
          commentEmails,
        },
      }),
    ),
    http.put('*/api/v1/me/emails', async ({ request }) => {
      commentEmails = ((await request.json()) as { comments: boolean }).comments;
      return new HttpResponse(null, { status: 204 });
    }),
    http.get('*/api/v1/me/sessions', () => HttpResponse.json({ data: sessions })),
    http.delete('*/api/v1/me/sessions/:id', ({ params }) => {
      sessions = sessions.filter((one) => one.id !== Number(params.id));
      return new HttpResponse(null, { status: 204 });
    }),
    http.delete('*/api/v1/me/sessions', () => {
      sessions = sessions.filter((one) => one.current);
      return new HttpResponse(null, { status: 204 });
    }),
    http.get('*/api/v1/me/sign-ins', () =>
      HttpResponse.json({ data: [], meta: { page: 1, perPage: 20, total: 0 } }),
    ),
  );
}

describe('my account', () => {
  it('ends one session, then all the others, and never offers to end this one', async () => {
    serve();
    const user = userEvent.setup();
    renderWithProviders(<AccountPanels />);

    expect(await screen.findByText('Esta sessão')).toBeInTheDocument();
    expect(
      screen.queryByRole('button', { name: 'Encerrar a sessão em Chrome, Windows' }),
    ).not.toBeInTheDocument();
    expect(screen.getByText('Aparelho desconhecido')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'Encerrar todas as outras' }));
    await waitFor(() => expect(screen.queryByText('Firefox, Linux')).not.toBeInTheDocument());
    expect(screen.getByText('Chrome, Windows')).toBeInTheDocument();
    expect(await screen.findByText('Nenhuma entrada ainda.')).toBeInTheDocument();
  });

  it('turns off the emails about comments', async () => {
    serve();
    const user = userEvent.setup();
    renderWithProviders(<AccountPanels />);
    const emails = await screen.findByRole('switch', { name: 'Comentários dos painéis' });
    expect(emails).toBeChecked();
    await user.click(emails);
    await waitFor(() => expect(emails).not.toBeChecked());
    await waitFor(() => expect(emails).toBeEnabled());
    expect(emails).not.toBeChecked();
  });

  it('puts the answer of the server on the field that it is about', async () => {
    serve();
    const sent: unknown[] = [];
    server.use(
      http.put('*/api/v1/me/password', async ({ request }) => {
        sent.push(await request.json());
        return HttpResponse.json(
          {
            error: {
              code: 'validation.failed',
              message: '',
              details: { currentPassword: ['current_password'], password: ['common'] },
            },
          },
          { status: 422 },
        );
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(<AccountPanels />);

    const save = await screen.findByRole('button', { name: 'Trocar a senha' });
    expect(await screen.findByText('Pelo menos 12 caracteres.')).toBeInTheDocument();
    await user.type(screen.getByLabelText('Senha atual'), 'old one');
    await user.type(screen.getByLabelText('Nova senha'), 'eleven char');
    await user.type(screen.getByLabelText('Repita a nova senha'), 'eleven char');
    expect(save).toBeDisabled();
    await user.type(screen.getByLabelText('Nova senha'), 's');
    expect(screen.getByText('As senhas não coincidem')).toBeInTheDocument();
    await user.type(screen.getByLabelText('Repita a nova senha'), 's');
    await user.click(save);

    expect(await screen.findByText('A senha atual não confere')).toBeInTheDocument();
    expect(screen.getByText(/uma das primeiras que alguém tentaria/)).toBeInTheDocument();
    expect(sent).toEqual([{ currentPassword: 'old one', password: 'eleven chars' }]);
  });

  it.each([
    [false, /não tem senha aqui/],
    [true, /saia e entre com ela/],
  ])('explains why there is no form (has a password: %s)', async (hasPassword, reason) => {
    serve({ canChangePassword: false, hasPassword });
    renderWithProviders(<AccountPanels />);
    expect(await screen.findByText(reason)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Trocar a senha' })).not.toBeInTheDocument();
  });
});

describe('for administrators', () => {
  it('ends the session of a member in this organization', async () => {
    const ended: string[] = [];
    server.use(
      http.get('*/api/v1/organizations/members/LEO/sessions', () =>
        HttpResponse.json({ data: ended.length > 0 ? [] : [session(9, 'Safari, iPhone')] }),
      ),
      http.get('*/api/v1/organizations/members/LEO/second-factor', () =>
        HttpResponse.json({ data: { on: false, hasPassword: true, since: null, kept: null } }),
      ),
      http.delete('*/api/v1/organizations/members/LEO/sessions/:id', ({ params }) => {
        ended.push(String(params.id));
        return new HttpResponse(null, { status: 204 });
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(
      <MemberSessionsDialog member={{ ulid: 'LEO', name: 'Leo' }} onClose={() => {}} />,
    );
    const dialog = within(await screen.findByRole('dialog', { name: 'Sessões de Leo' }));
    await user.click(
      await dialog.findByRole('button', { name: 'Encerrar a sessão em Safari, iPhone' }),
    );
    expect(await dialog.findByText('Nenhuma sessão aberta.')).toBeInTheDocument();
    expect(ended).toEqual(['9']);
  });

  it('filters the attempts that failed, and can try again after an error', async () => {
    let fail = true;
    const asked: string[] = [];
    server.use(
      http.get('*/api/v1/organizations/current/sign-ins', ({ request }) => {
        const query = new URL(request.url).searchParams;
        asked.push(`${query.get('outcome')} ${query.get('page')}`);
        if (fail) return HttpResponse.json({ error: { code: 'x', message: '' } }, { status: 500 });
        const one = {
          id: 1,
          method: 'password',
          outcome: 'wrong_password',
          device: 'Chrome, Windows',
          ipAddress: '203.0.113.7',
          createdAt: '2026-12-26T10:00:00+00:00',
          user: { ulid: 'LEO', name: 'Leo', email: 'leo@example.com' },
        };
        return HttpResponse.json({ data: [one], meta: { page: 1, perPage: 20, total: 21 } });
      }),
    );
    const user = userEvent.setup();
    renderWithProviders(<SignInsPanel team />);

    expect(await screen.findByRole('alert')).toHaveTextContent('Não foi possível carregar.');
    fail = false;
    await user.click(screen.getByRole('button', { name: 'Tentar novamente' }));
    expect(await screen.findByText('Senha errada')).toBeInTheDocument();
    expect(screen.getByText('senha · Chrome, Windows · 203.0.113.7')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Mais antigas' }));
    await user.click(screen.getByRole('switch', { name: 'Só as que falharam' }));
    await waitFor(() => expect(asked.at(-1)).toBe('refused 1'));
    expect(asked).toContain('null 2');
  });
});
