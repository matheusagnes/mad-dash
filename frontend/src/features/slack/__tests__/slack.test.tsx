import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { makeMembership, renderWithProviders } from '@/features/settings/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import { MySlackPanel } from '../MySlackPanel';
import { SlackPanel } from '../SlackPanel';

const server = setupTestServer();
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
const path = '*/api/v1/ai/slack';
const app = (team: string | null) => ({ data: { team, inChannels: false, manifest: '{}' } });

it('connects an app, and says why Slack did not take it', async () => {
  let team: string | null = null;
  const sent: unknown[] = [];
  server.use(
    http.get(path, () => HttpResponse.json(app(team))),
    http.put(path, async ({ request }) => {
      sent.push(await request.json());
      if (sent.length === 1)
        return HttpResponse.json(
          {
            error: { code: 'ai.slack_refused', message: 'x', details: { reason: 'invalid_auth' } },
          },
          { status: 422 },
        );
      team = 'Padaria';
      return HttpResponse.json(app(team));
    }),
  );
  renderWithProviders(<SlackPanel />);
  const user = userEvent.setup();
  await user.type(await screen.findByLabelText('Token do bot'), 'token');
  await user.type(screen.getByLabelText('Signing secret'), 'secret');
  await user.click(screen.getByRole('button', { name: 'Conectar' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('invalid_auth');
  await user.click(screen.getByRole('button', { name: 'Conectar' }));
  expect(await screen.findByText(/Conectado a Padaria/)).toBeInTheDocument();
  expect(sent[1]).toEqual({ token: 'token', signingSecret: 'secret', inChannels: false });
  await user.click(screen.getByRole('switch', { name: 'Responder em canais' }));
  expect(sent[2]).toEqual({ inChannels: true });
});

it('gives a person the code to send in Slack', async () => {
  server.use(
    http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: makeMembership('editor') })),
    http.get(`${path}/me`, () => HttpResponse.json({ data: { team: 'Padaria', linked: false } })),
    http.post(`${path}/me/code`, () =>
      HttpResponse.json({ data: { code: 'ABCDEFGH2345', minutes: 10 } }, { status: 201 }),
    ),
  );
  renderWithProviders(<MySlackPanel />);
  await userEvent.click(await screen.findByRole('button', { name: 'Gerar código' }));
  expect(await screen.findByText('ABCDEFGH2345')).toBeInTheDocument();
});
