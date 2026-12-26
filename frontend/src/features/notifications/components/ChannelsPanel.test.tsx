import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { CHANNEL_ULID, makeChannel, renderWithProviders } from '../__tests__/test-utils';
import type { ChannelPayload } from '../types';
import { ChannelsPanel } from './ChannelsPanel';

/**
 * The panel reads the caller's role from /auth/me (useCurrentRole); these
 * suites run as an owner, since the write controls are the point. The
 * read-only case flips this one handler.
 */
function membershipHandler(role: 'owner' | 'editor' = 'owner') {
  return http.get('*/api/v1/auth/me', () =>
    HttpResponse.json({
      data: {
        user: { ulid: 'user-1', name: 'Ana', email: 'ana@example.com' },
        organizations: [{ ulid: 'org-1', name: 'Acme', slug: 'acme', role, current: true }],
      },
    }),
  );
}

const server = setupTestServer(membershipHandler());

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

describe('ChannelsPanel', () => {
  it('lists channels with the redacted summary and their health', async () => {
    server.use(
      http.get('*/api/v1/notification-channels', () =>
        HttpResponse.json({
          data: [
            makeChannel({ name: '#vendas', lastDeliveryAt: '2026-08-16T09:00:00+00:00' }),
            makeChannel({
              ulid: 'chan-2',
              type: 'webhook',
              name: 'CRM',
              summary: 'crm.example.com',
              hasSecret: true,
              lastError: 'HTTP 404',
              lastErrorAt: '2026-08-16T10:00:00+00:00',
            }),
          ],
        }),
      ),
    );

    renderWithProviders(<ChannelsPanel />);

    expect(await screen.findByText('#vendas')).toBeInTheDocument();
    // The host, never the path — the incoming-webhook URL is the credential.
    expect(screen.getByText('hooks.slack.com')).toBeInTheDocument();
    expect(screen.getByText(/Último envio:/)).toBeInTheDocument();
    expect(screen.getByText(/HTTP 404/)).toBeInTheDocument();
  });

  it('shows an empty state when nothing is configured', async () => {
    server.use(http.get('*/api/v1/notification-channels', () => HttpResponse.json({ data: [] })));

    renderWithProviders(<ChannelsPanel />);

    expect(await screen.findByText(/Nenhum canal ainda/)).toBeInTheDocument();
    // The empty state has to do three jobs: say what is missing, say why
    // anyone would want one, and offer the one action that fixes it.
    expect(
      screen.getByText(
        /Crie um para mandar alertas ao Slack, ao Telegram, ao Discord, por e-mail ou para um sistema seu\./,
      ),
    ).toBeInTheDocument();
    expect(screen.getByText(/Um canal é para onde vão os alertas/)).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Novo canal' })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Primeiros passos' })).toBeInTheDocument();
  });

  it('offers a non-admin the explanation without a button that would only 403', async () => {
    server.use(
      membershipHandler('editor'),
      http.get('*/api/v1/notification-channels', () => HttpResponse.json({ data: [] })),
    );

    renderWithProviders(<ChannelsPanel />);

    expect(await screen.findByText(/Nenhum canal ainda/)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Novo canal' })).toBeNull();
  });

  it('creates a Slack channel from the form', async () => {
    let created: ChannelPayload | null = null;

    server.use(
      http.get('*/api/v1/notification-channels', () => HttpResponse.json({ data: [] })),
      http.post('*/api/v1/notification-channels', async ({ request }) => {
        created = (await request.json()) as ChannelPayload;
        return HttpResponse.json({ data: makeChannel() }, { status: 201 });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(<ChannelsPanel />);

    await user.click(await screen.findByRole('button', { name: 'Novo canal' }));
    await user.selectOptions(screen.getByLabelText('Tipo'), 'slack');
    await user.type(screen.getByLabelText('Nome'), '#vendas');
    await user.type(screen.getByLabelText('URL'), 'https://hooks.slack.com/services/T/B/x');
    await user.click(screen.getByRole('button', { name: 'Salvar' }));

    await waitFor(() =>
      expect(created).toEqual({
        type: 'slack',
        name: '#vendas',
        config: { url: 'https://hooks.slack.com/services/T/B/x' },
        enabled: true,
      }),
    );
  });

  it('surfaces the generated webhook secret exactly once, with a warning', async () => {
    server.use(
      http.get('*/api/v1/notification-channels', () => HttpResponse.json({ data: [] })),
      http.post('*/api/v1/notification-channels', () =>
        HttpResponse.json(
          { data: { ...makeChannel({ type: 'webhook', name: 'CRM' }), secret: 'sup3rsecret-hex' } },
          { status: 201 },
        ),
      ),
    );

    const user = userEvent.setup();
    renderWithProviders(<ChannelsPanel />);

    await user.click(await screen.findByRole('button', { name: 'Novo canal' }));
    await user.selectOptions(screen.getByLabelText('Tipo'), 'webhook');
    await user.type(screen.getByLabelText('Nome'), 'CRM');
    await user.type(screen.getByLabelText('URL'), 'https://crm.example.com/hooks/mad');
    await user.click(screen.getByRole('button', { name: 'Salvar' }));

    expect(await screen.findByDisplayValue('sup3rsecret-hex')).toBeInTheDocument();
    expect(screen.getByText(/aparece uma única vez/)).toBeInTheDocument();
  });

  it('renders a channel_invalid failure inline on the offending field', async () => {
    server.use(
      http.get('*/api/v1/notification-channels', () => HttpResponse.json({ data: [] })),
      http.post('*/api/v1/notification-channels', () =>
        HttpResponse.json(
          {
            error: {
              code: 'notification.channel_invalid',
              message: 'A Slack incoming webhook looks like https://hooks.slack.com/services/…',
              details: { field: 'url' },
            },
          },
          { status: 422 },
        ),
      ),
    );

    const user = userEvent.setup();
    renderWithProviders(<ChannelsPanel />);

    await user.click(await screen.findByRole('button', { name: 'Novo canal' }));
    await user.selectOptions(screen.getByLabelText('Tipo'), 'slack');
    await user.type(screen.getByLabelText('Nome'), '#vendas');
    await user.type(screen.getByLabelText('URL'), 'https://example.com/nope');
    await user.click(screen.getByRole('button', { name: 'Salvar' }));

    expect(await screen.findByRole('alert')).toHaveTextContent('incoming webhook');
  });

  it('reports a successful test send inline', async () => {
    server.use(
      http.get('*/api/v1/notification-channels', () =>
        HttpResponse.json({ data: [makeChannel()] }),
      ),
      http.post('*/api/v1/notification-channels/:ulid/test', ({ params }) => {
        expect(params.ulid).toBe(CHANNEL_ULID);
        return HttpResponse.json({
          data: { ok: true, error: null, channel: makeChannel() },
        });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(<ChannelsPanel />);

    await user.click(await screen.findByRole('button', { name: /Enviar teste/ }));

    expect(await screen.findByText('Teste entregue com sucesso.')).toBeInTheDocument();
  });

  it('reports a failed test send inline, with the reason', async () => {
    server.use(
      http.get('*/api/v1/notification-channels', () =>
        HttpResponse.json({ data: [makeChannel()] }),
      ),
      http.post('*/api/v1/notification-channels/:ulid/test', () =>
        HttpResponse.json({
          // A failed delivery is a RESULT, not an error response — the button
          // must render it, not throw it at the generic error funnel.
          data: { ok: false, error: 'HTTP 404: no_service', channel: makeChannel() },
        }),
      ),
    );

    const user = userEvent.setup();
    renderWithProviders(<ChannelsPanel />);

    await user.click(await screen.findByRole('button', { name: /Enviar teste/ }));

    expect(await screen.findByText(/HTTP 404: no_service/)).toBeInTheDocument();
  });

  it('deletes a channel through the confirmation dialog', async () => {
    let deleted = false;

    server.use(
      http.get('*/api/v1/notification-channels', () =>
        HttpResponse.json({ data: [makeChannel()] }),
      ),
      http.delete('*/api/v1/notification-channels/:ulid', () => {
        deleted = true;
        return new HttpResponse(null, { status: 204 });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(<ChannelsPanel />);

    await user.click(await screen.findByRole('button', { name: /Excluir canal/ }));
    await user.click(await screen.findByRole('button', { name: 'Excluir' }));

    await waitFor(() => expect(deleted).toBe(true));
  });

  it('edits a channel, omitting the URL it was not asked to change', async () => {
    let patched: Partial<ChannelPayload> | null = null;

    server.use(
      http.get('*/api/v1/notification-channels', () =>
        HttpResponse.json({ data: [makeChannel({ name: '#vendas' })] }),
      ),
      http.patch('*/api/v1/notification-channels/:ulid', async ({ request }) => {
        patched = (await request.json()) as Partial<ChannelPayload>;
        return HttpResponse.json({ data: makeChannel({ name: '#receita' }) });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(<ChannelsPanel />);

    await user.click(await screen.findByRole('button', { name: /Editar canal/ }));

    const name = screen.getByLabelText('Nome');
    await user.clear(name);
    await user.type(name, '#receita');
    await user.click(screen.getByRole('button', { name: 'Salvar' }));

    // A blank URL means "keep the stored one" — the key must not be sent at all.
    await waitFor(() => expect(patched).toEqual({ name: '#receita', enabled: true }));
  });

  it('prefills an email channel and sends the list it was edited down to', async () => {
    let patched: Partial<ChannelPayload> | null = null;

    server.use(
      http.get('*/api/v1/notification-channels', () =>
        HttpResponse.json({
          data: [
            makeChannel({
              type: 'email',
              name: 'Diretoria',
              summary: 'ana@example.com, bruno@example.com',
              recipients: ['ana@example.com', 'bruno@example.com'],
              recipientCount: 2,
            }),
          ],
        }),
      ),
      http.patch('*/api/v1/notification-channels/:ulid', async ({ request }) => {
        patched = (await request.json()) as Partial<ChannelPayload>;
        return HttpResponse.json({ data: makeChannel({ type: 'email' }) });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(<ChannelsPanel />);

    await user.click(await screen.findByRole('button', { name: /Editar canal/ }));

    // Addresses are not credentials: the stored list is there to edit, not to
    // retype from memory.
    expect(await screen.findByText('bruno@example.com')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'Remover bruno@example.com' }));
    await user.click(screen.getByRole('button', { name: 'Salvar' }));

    await waitFor(() =>
      expect(patched).toEqual({
        name: 'Diretoria',
        enabled: true,
        config: { recipients: ['ana@example.com'] },
      }),
    );
  });

  it('is read-only for a member who is not an admin', async () => {
    server.use(
      membershipHandler('editor'),
      http.get('*/api/v1/notification-channels', () =>
        HttpResponse.json({ data: [makeChannel({ name: '#vendas' })] }),
      ),
    );

    renderWithProviders(<ChannelsPanel />);

    // The list is visible (the pickers offer these channels) …
    expect(await screen.findByText('#vendas')).toBeInTheDocument();
    expect(await screen.findByText(/Só administradores/)).toBeInTheDocument();
    // … but nothing that writes is.
    expect(screen.queryByRole('button', { name: 'Novo canal' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /Enviar teste/ })).not.toBeInTheDocument();
  });

  it('takes the token of a bot, and never shows it again', async () => {
    const bot = makeChannel({
      type: 'telegram',
      name: 'Diretoria',
      summary: '-1001234567890',
      chat: '-1001234567890',
    });
    const sent: unknown[] = [];
    server.use(
      http.get('*/api/v1/notification-channels', () => HttpResponse.json({ data: [bot] })),
      http.patch('*/api/v1/notification-channels/:ulid', async ({ request }) => {
        sent.push(await request.json());
        if (sent.length === 1) return HttpResponse.json({ data: bot });

        return HttpResponse.json(
          {
            error: {
              code: 'notification.channel_invalid',
              message: 'A Telegram chat is a number.',
              details: { field: 'chat' },
            },
          },
          { status: 422 },
        );
      }),
    );
    renderWithProviders(<ChannelsPanel />);

    await userEvent.click(await screen.findByRole('button', { name: 'Editar canal Diretoria' }));
    expect(screen.getByLabelText('Token do robô')).toHaveValue('');
    expect(screen.getByLabelText('Chat')).toHaveValue('-1001234567890');
    await userEvent.click(screen.getByRole('button', { name: 'Salvar' }));
    // Nobody typed another token, so the stored one stays.
    await waitFor(() => expect(sent).toHaveLength(1));
    expect(sent[0]).toMatchObject({ config: { chat: '-1001234567890' } });
    expect(sent[0]).not.toHaveProperty('config.token');

    await userEvent.click(await screen.findByRole('button', { name: 'Editar canal Diretoria' }));
    await userEvent.clear(screen.getByLabelText('Chat'));
    await userEvent.type(screen.getByLabelText('Chat'), 'vendas');
    await userEvent.click(screen.getByRole('button', { name: 'Salvar' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('O chat é um número');
  });
});
