import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { renderWithProviders } from '@/features/settings/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import type { Webhook, WebhookDelivery } from '../api';
import { WebhooksPanel } from '../WebhooksPanel';

const server = setupTestServer();
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

const path = '*/api/v1/webhooks';
const events = ['dashboard.created', 'dashboard.published', 'file.ready'];
const hook: Webhook = {
  ulid: 'HOOK1',
  name: 'Portal',
  host: 'portal.example.com',
  events: ['file.ready'],
  enabled: true,
  stoppedFor: null,
  lastDeliveredAt: null,
  lastError: null,
  oldSecretUntil: null,
  createdAt: '2026-12-01T10:00:00+00:00',
  createdBy: 'Ana',
};
const delivery: WebhookDelivery = {
  ulid: 'DELIVERY1',
  event: 'file.ready',
  status: 'failed',
  attempts: 7,
  httpStatus: 502,
  error: 'HTTP 502',
  nextAttemptAt: null,
  deliveredAt: null,
  createdAt: '2026-12-01T10:00:00+00:00',
  body: '{"event":"file.ready","subject":{"name":"<img src=x onerror=alert(1)>"}}',
};

it('creates a webhook and shows its secret once', async () => {
  let hooks: Webhook[] = [];
  const sent: unknown[] = [];
  server.use(
    http.get(path, () => HttpResponse.json({ data: { webhooks: hooks, events } })),
    http.post(path, async ({ request }) => {
      sent.push(await request.json());
      hooks = [hook];
      return HttpResponse.json({ data: { ...hook, secret: 'mdwh_secret' } }, { status: 201 });
    }),
  );
  const user = userEvent.setup();
  renderWithProviders(<WebhooksPanel />);
  expect(await screen.findByText('Nenhum webhook ainda.')).toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Criar webhook' }));
  const dialog = within(await screen.findByRole('dialog'));
  await user.type(dialog.getByLabelText('Nome'), 'Portal');
  await user.type(dialog.getByLabelText('Endereço'), 'https://portal.example.com/x');
  expect(dialog.getByRole('button', { name: 'Salvar' })).toBeDisabled();
  await user.click(dialog.getByRole('checkbox', { name: /Arquivo pronto/ }));
  await user.click(dialog.getByRole('checkbox', { name: /Dashboard criado/ }));
  await user.click(dialog.getByRole('button', { name: 'Salvar' }));
  expect(await screen.findByLabelText('Segredo')).toHaveValue('mdwh_secret');
  expect(sent).toEqual([
    {
      name: 'Portal',
      url: 'https://portal.example.com/x',
      events: ['dashboard.created', 'file.ready'],
    },
  ]);
  await user.click(screen.getByRole('button', { name: 'Já copiei' }));
  expect(await screen.findByText('portal.example.com')).toBeInTheDocument();
  expect(document.body.innerHTML).not.toContain('mdwh_secret');
});

it('says how a test went, and turns off one that nobody waits for', async () => {
  const changes: unknown[] = [];
  server.use(
    http.get(path, () =>
      HttpResponse.json({ data: { webhooks: [{ ...hook, stoppedFor: 'gone' }], events } }),
    ),
    http.post(`${path}/HOOK1/test`, () => HttpResponse.json({ data: delivery })),
    http.patch(`${path}/HOOK1`, async ({ request }) => {
      changes.push(await request.json());
      return HttpResponse.json({ data: hook });
    }),
  );
  const user = userEvent.setup();
  renderWithProviders(<WebhooksPanel />);
  expect(await screen.findByText('Desligado: o endereço não existe mais')).toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Testar Portal' }));
  expect(await screen.findByText('O teste não chegou: HTTP 502')).toBeInTheDocument();
  await user.click(screen.getByRole('switch', { name: 'Webhook Portal ligado' }));
  await waitFor(() => expect(changes).toEqual([{ enabled: false }]));
});

it('shows what was sent and sends it again', async () => {
  const again: string[] = [];
  server.use(
    http.get(path, () => HttpResponse.json({ data: { webhooks: [hook], events } })),
    http.get(`${path}/HOOK1/deliveries`, () => HttpResponse.json({ data: [delivery] })),
    http.post(`${path}/HOOK1/deliveries/:id/resend`, ({ params }) => {
      again.push(String(params.id));
      return HttpResponse.json({ data: { ...delivery, status: 'waiting' } }, { status: 202 });
    }),
  );
  const user = userEvent.setup();
  renderWithProviders(<WebhooksPanel />);
  await user.click(await screen.findByRole('button', { name: 'Histórico de Portal' }));
  const dialog = within(await screen.findByRole('dialog'));
  expect(await dialog.findByText('Desistiu')).toBeInTheDocument();
  expect(dialog.getByText(/7 tentativas · HTTP 502/)).toBeInTheDocument();
  expect(document.querySelector('img')).toBeNull();
  await user.click(dialog.getByRole('button', { name: /Enviar de novo file.ready/ }));
  await waitFor(() => expect(again).toEqual(['DELIVERY1']));
});
