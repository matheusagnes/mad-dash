import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { Toaster } from '@/shared/ui/sonner';
import { renderWithProviders } from '@/features/settings/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import type { LinkedProvider } from '../api';
import { ProvidersPanel } from '../ProvidersPanel';

const server = setupTestServer();
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

const path = '*/api/v1/me/providers';
const google: LinkedProvider = {
  provider: 'google',
  opens: true,
  email: 'ana@example.com',
  linkedAt: '2026-12-20T10:00:00+00:00',
};

function serve(first: LinkedProvider[], mine = true) {
  const sent: unknown[] = [];
  let providers = first;
  server.use(
    http.get(path, () => HttpResponse.json({ data: { mine, providers } })),
    http.get('*/api/v1/me/account', () =>
      HttpResponse.json({
        data: {
          method: 'password',
          hasPassword: true,
          canChangePassword: true,
          secondFactor: { on: false, since: null, recoveryCodesLeft: 0, mine: true },
        },
      }),
    ),
    http.delete(`${path}/google`, () => {
      providers = [{ provider: 'google', opens: false, email: null, linkedAt: null }];
      return new HttpResponse(null, { status: 204 });
    }),
    http.post(`${path}/google`, async ({ request }) => {
      sent.push(await request.json());
      providers = [{ provider: 'google', opens: true, email: null, linkedAt: null }];
      return new HttpResponse(null, { status: 204 });
    }),
  );
  return sent;
}

it('unlinks one, and asks for the password to allow it again', async () => {
  const sent = serve([google]);
  const user = userEvent.setup();
  renderWithProviders(<ProvidersPanel />);
  expect(await screen.findByText('Google · ana@example.com')).toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Desligar Google' }));
  await user.click(
    within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Desligar' }),
  );
  expect(await screen.findByText('Desligada: não abre a sua conta.')).toBeInTheDocument();

  await user.click(screen.getByRole('button', { name: 'Permitir Google de novo' }));
  await user.type(await screen.findByLabelText('Senha atual'), 'secret');
  await user.click(screen.getByRole('button', { name: 'Permitir de novo' }));
  await waitFor(() => expect(sent).toEqual([{ currentPassword: 'secret' }]));
  expect(await screen.findByText(/quando o e-mail de lá é o mesmo/)).toBeInTheDocument();
});

it('says why the only way in stays', async () => {
  serve([google]);
  server.use(
    http.delete(`${path}/google`, () =>
      HttpResponse.json(
        {
          error: { code: 'validation.failed', message: '', details: { provider: ['only_way_in'] } },
        },
        { status: 422 },
      ),
    ),
  );
  const user = userEvent.setup();
  renderWithProviders(
    <>
      <ProvidersPanel />
      <Toaster />
    </>,
  );
  await user.click(await screen.findByRole('button', { name: 'Desligar Google' }));
  await user.click(
    within(await screen.findByRole('alertdialog')).getByRole('button', { name: 'Desligar' }),
  );
  expect(await screen.findByText(/É o único jeito de você entrar/)).toBeInTheDocument();
});

it('shows nothing without providers, and no button when the company decides', async () => {
  serve([google], false);
  renderWithProviders(<ProvidersPanel />);
  expect(await screen.findByText(/A sua empresa cuida/)).toBeInTheDocument();
  expect(screen.queryByRole('button')).not.toBeInTheDocument();
});
