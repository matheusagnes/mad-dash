import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { CHANNEL_ULID, makeChannel, renderWithProviders } from '../__tests__/test-utils';
import type { ChannelPayload, WhatsAppDetails } from '../types';
import { ChannelsPanel } from './ChannelsPanel';

const server = setupTestServer(
  http.get('*/api/v1/auth/me', () =>
    HttpResponse.json({
      data: {
        user: { ulid: 'user-1', name: 'Ana', email: 'ana@example.com' },
        organizations: [
          { ulid: 'org-1', name: 'Acme', slug: 'acme', role: 'owner', current: true },
        ],
      },
    }),
  ),
  http.post('*/api/v1/notification-channels/whatsapp/templates', () =>
    HttpResponse.json({
      data: {
        templates: [
          {
            name: 'report',
            language: 'pt_BR',
            category: 'UTILITY',
            body: '{{1}}: {{2}}',
            footer: 'Responda SAIR',
            variables: ['1', '2'],
            named: false,
            problem: '',
          },
          {
            name: 'silent',
            language: 'pt_BR',
            category: 'UTILITY',
            body: 'Oi',
            footer: '',
            variables: [],
            named: false,
            problem: 'no_way_out',
          },
        ],
        fills: ['title', 'numbers', 'date', 'organization', 'link'],
        dailyLimit: 200,
      },
    }),
  ),
);

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

const details: WhatsAppDetails = {
  number: '106540352242922',
  business: '102290129340398',
  template: 'report',
  language: 'pt_BR',
  values: ['title', 'numbers'],
  people: [{ phone: '+5511987654321', name: 'Bia', how: 'assinou', stopped: true }],
  callbackUrl: 'https://bi.example.com/api/whatsapp/v1/01c',
  verifyToken: 'abc123',
  heard: false,
  sentToday: 3,
  dailyLimit: 200,
};

function existing(change: Partial<WhatsAppDetails> = {}) {
  server.use(
    http.get('*/api/v1/notification-channels', () =>
      HttpResponse.json({ data: [makeChannel({ type: 'whatsapp', name: 'Diretoria' })] }),
    ),
    http.get('*/api/v1/notification-channels/:ulid/whatsapp', () =>
      HttpResponse.json({ data: { ...details, ...change } }),
    ),
  );
}

it('creates a channel with a template that says how to stop and who agreed', async () => {
  let sent: ChannelPayload | null = null;
  server.use(
    http.get('*/api/v1/notification-channels', () => HttpResponse.json({ data: [] })),
    http.post('*/api/v1/notification-channels', async ({ request }) => {
      sent = (await request.json()) as ChannelPayload;
      return HttpResponse.json({ data: makeChannel({ type: 'whatsapp' }) }, { status: 201 });
    }),
  );
  const user = userEvent.setup();
  renderWithProviders(<ChannelsPanel />);
  await user.click(await screen.findByRole('button', { name: 'Novo canal' }));
  await user.selectOptions(screen.getByLabelText('Tipo'), 'whatsapp');
  expect(screen.getByText(/A Meta cobra por mensagem/)).toBeInTheDocument();
  await user.type(screen.getByLabelText('Nome', { selector: '#channel-name' }), 'Diretoria');
  await user.type(screen.getByLabelText('ID do número de telefone'), '106540352242922');
  await user.type(screen.getByLabelText('ID da conta do WhatsApp Business'), '102290129340398');
  await user.type(screen.getByLabelText('Token de um usuário do sistema'), 'EAAJB');
  await user.type(screen.getByLabelText('Chave secreta do aplicativo'), 'abc');
  await user.click(screen.getByRole('button', { name: 'Buscar modelos' }));
  const templates = await screen.findByLabelText('Modelo de mensagem');
  expect(
    within(templates).getByRole('option', { name: /silent.*não diz como parar/ }),
  ).toBeDisabled();
  expect(screen.getByText(/no máximo 200 mensagens por dia/)).toBeInTheDocument();
  await user.selectOptions(templates, 'report pt_BR');
  await user.selectOptions(screen.getByLabelText('{{2}}'), 'link');
  await user.type(screen.getByLabelText('Número com o país'), '+5511987654321');
  await user.type(screen.getByLabelText('Como aceitou'), 'assinou o termo');
  await user.click(screen.getByRole('button', { name: 'Salvar' }));
  await waitFor(() => expect(sent).not.toBeNull());
  expect(sent).toEqual({
    type: 'whatsapp',
    name: 'Diretoria',
    enabled: true,
    config: {
      number: '106540352242922',
      business: '102290129340398',
      token: 'EAAJB',
      secret: 'abc',
      template: 'report',
      language: 'pt_BR',
      values: ['title', 'link'],
      people: [{ phone: '+5511987654321', name: '', how: 'assinou o termo' }],
    },
  });
});

it('says what is left to do at Meta until the service reaches the server', async () => {
  existing();
  renderWithProviders(<ChannelsPanel />);
  expect(await screen.findByLabelText('URL de retorno')).toHaveValue(details.callbackUrl);
  expect(screen.getByLabelText('Token de verificação')).toHaveValue('abc123');
});

it('shows who asked to stop, and keeps the secrets that were not typed', async () => {
  existing({ heard: true });
  let sent: Partial<ChannelPayload> | null = null;
  server.use(
    http.patch(`*/api/v1/notification-channels/${CHANNEL_ULID}`, async ({ request }) => {
      sent = (await request.json()) as Partial<ChannelPayload>;
      return HttpResponse.json(
        {
          error: {
            code: 'notification.channel_invalid',
            message: 'no',
            details: { field: 'people' },
          },
        },
        { status: 422 },
      );
    }),
  );
  const user = userEvent.setup();
  renderWithProviders(<ChannelsPanel />);
  expect(await screen.findByText(/3 de 200/)).toHaveTextContent('1 pessoa pediu para parar');
  await user.click(screen.getByRole('button', { name: 'Editar canal Diretoria' }));
  expect(await screen.findByText('Pediu para parar')).toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Salvar' }));
  expect(await screen.findByText(/Escreva cada número com \+/)).toBeInTheDocument();
  expect(sent!.config).not.toHaveProperty('token');
  expect(sent!.config).not.toHaveProperty('secret');
  expect(sent!.config?.people).toEqual([{ phone: '+5511987654321', name: 'Bia', how: 'assinou' }]);
});
