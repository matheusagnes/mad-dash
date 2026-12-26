import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { renderWithProviders } from '../__tests__/test-utils';
import type { MailPayload, MailSettings } from '../mail';
import { MailPanel } from './MailPanel';

const stored: MailSettings = {
  senderName: null,
  replyTo: null,
  style: 'separate',
  domains: [],
  server: null,
};
const address = '*/api/v1/organizations/current/mail';
const server = setupTestServer(http.get(address, () => HttpResponse.json({ data: stored })));

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

it('tries a server before saving it, and says when it does not answer', async () => {
  const tried: MailPayload[] = [];
  let saved: unknown;
  server.use(
    http.post(`${address}/test`, async ({ request }) => {
      tried.push((await request.json()) as MailPayload);
      return HttpResponse.json({
        data: { ok: tried.length > 1, error: 'SMTP 535', to: 'ana@example.com' },
      });
    }),
    http.put(address, async ({ request }) => {
      saved = await request.json();
      return HttpResponse.json({ data: stored });
    }),
  );
  renderWithProviders(<MailPanel />);
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText('Domínios aprovados'), 'acme.com, loja.com.br');
  await user.click(screen.getByRole('switch', { name: 'Usar o nosso servidor de e-mail' }));
  await user.type(screen.getByLabelText('Servidor SMTP'), 'smtp.acme.com');
  await user.selectOptions(screen.getByLabelText('Proteção'), 'TLS');
  await user.type(screen.getByLabelText('Usuário'), 'bi');
  await user.type(screen.getByLabelText('Senha'), 'segredo');
  await user.type(screen.getByLabelText('Endereço de quem envia'), 'bi@acme.com');
  const test = screen.getByRole('button', { name: 'Enviar teste para mim' });
  await user.click(test);
  expect(await screen.findByText('Falhou: SMTP 535')).toBeInTheDocument();
  await user.click(test);
  expect(await screen.findByText('Teste enviado para ana@example.com.')).toBeInTheDocument();
  expect(saved).toBeUndefined();
  await user.click(screen.getByRole('button', { name: 'Salvar' }));
  await waitFor(() => expect(saved).toEqual(tried[1]));
  expect(saved).toMatchObject({
    domains: ['acme.com', 'loja.com.br'],
    server: { host: 'smtp.acme.com', port: 465, encryption: 'tls', password: 'segredo' },
  });
});

it('keeps the password without showing it, and asks for it when the server is another one', async () => {
  let sent: MailPayload | undefined;
  server.use(
    http.get(address, () =>
      HttpResponse.json({
        data: {
          ...stored,
          server: {
            host: 'smtp.acme.com',
            port: 587,
            encryption: 'starttls',
            username: 'bi',
            hasPassword: true,
            senderAddress: 'bi@acme.com',
          },
        },
      }),
    ),
    http.put(address, async ({ request }) => {
      sent = (await request.json()) as MailPayload;
      return HttpResponse.json(
        {
          error: {
            code: 'validation.failed',
            message: 'x',
            details: { reason: 'password_again', field: 'server.password' },
          },
        },
        { status: 422 },
      );
    }),
  );
  renderWithProviders(<MailPanel />);
  const user = userEvent.setup();
  expect(await screen.findByLabelText('Senha')).toHaveValue('');
  expect(screen.getByText(/Já há uma senha guardada/)).toBeInTheDocument();
  await user.clear(screen.getByLabelText('Servidor SMTP'));
  await user.type(screen.getByLabelText('Servidor SMTP'), 'smtp.other.com');
  await user.click(screen.getByRole('button', { name: 'Salvar' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('Digite a senha outra vez');
  expect(sent?.server).not.toHaveProperty('password');
});
