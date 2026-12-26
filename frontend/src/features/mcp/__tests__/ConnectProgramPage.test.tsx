import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { afterEach, beforeAll, beforeEach, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { makeMembership, renderWithProviders } from '@/features/settings/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import { ConnectProgramPage } from '../ConnectProgramPage';

const server = setupTestServer();
const ADDRESS = '*/api/v1/mcp/authorization';
const route = '/conectar?client_id=abc&redirect_uri=http%3A%2F%2F127.0.0.1%2Fcb&state=s1&scope=read+write';

const assign = vi.fn();
let sent: Record<string, unknown> | undefined;

function asks(over: Record<string, unknown> = {}) {
  server.use(
    http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: makeMembership('editor') })),
    http.get(ADDRESS, ({ request }) => {
      expect(new URL(request.url).searchParams.get('client_id')).toBe('abc');
      return HttpResponse.json({
        data: {
          program: '<img src=x onerror=alert(1)>',
          goesTo: 'http://127.0.0.1',
          connects: true,
          scopes: [
            { name: 'read', asked: true, tools: ['whoami'] },
            { name: 'write', asked: true, tools: ['create_widget'] },
            { name: 'delete', asked: false, tools: ['delete_widget'] },
          ],
          ...over,
        },
      });
    }),
    http.post(ADDRESS, async ({ request }) => {
      sent = (await request.json()) as Record<string, unknown>;
      return HttpResponse.json({ data: { goTo: 'http://127.0.0.1/cb?code=1&state=s1' } });
    }),
  );
}

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
beforeEach(() => {
  sent = undefined;
  assign.mockReset();
  vi.stubGlobal('location', { ...window.location, assign });
});
afterEach(() => vi.unstubAllGlobals());

it('shows who asks as text, who gets the answer, and lets the person choose', async () => {
  asks();
  const { container } = renderWithProviders(<ConnectProgramPage />, { route });
  const user = userEvent.setup();

  expect(await screen.findByRole('heading', { name: /<img src=x onerror/ })).toBeInTheDocument();
  expect(container.querySelector('img')).toBeNull();
  expect(screen.getByText(/A resposta vai para http:\/\/127\.0\.0\.1\./)).toBeInTheDocument();
  expect(screen.getByRole('checkbox', { name: /Ler/ })).toBeDisabled();
  await user.click(screen.getByRole('checkbox', { name: /Criar e mudar/ }));
  expect(screen.getByRole('checkbox', { name: /Apagar/ })).not.toBeChecked();
  await user.click(screen.getByRole('button', { name: 'Permitir' }));

  await waitFor(() => expect(assign).toHaveBeenCalledWith('http://127.0.0.1/cb?code=1&state=s1'));
  expect(sent).toEqual({
    client_id: 'abc',
    redirect_uri: 'http://127.0.0.1/cb',
    state: 's1',
    scope: 'read write',
    agree: true,
    scopes: ['read'],
  });
  expect(screen.getByText(/Volte para o programa/)).toBeInTheDocument();
});

it('tells the program that the person said no', async () => {
  asks();
  renderWithProviders(<ConnectProgramPage />, { route });
  await userEvent.click(await screen.findByRole('button', { name: 'Não permitir' }));
  await waitFor(() => expect(sent).toMatchObject({ agree: false, scopes: [] }));
});

it('offers nothing to allow where only administrators connect programs', async () => {
  asks({ connects: false });
  renderWithProviders(<ConnectProgramPage />, { route });
  expect(await screen.findByRole('alert')).toHaveTextContent('só administradores conectam');
  expect(screen.queryByRole('button', { name: 'Permitir' })).not.toBeInTheDocument();
});

it('goes nowhere when the program asked in a wrong way', async () => {
  asks();
  server.use(
    http.get(ADDRESS, () =>
      HttpResponse.json(
        { error: { code: 'mcp.connection_invalid', message: 'No.' } },
        { status: 422 },
      ),
    ),
  );
  renderWithProviders(<ConnectProgramPage />, { route });
  expect(await screen.findByText('Não dá para conectar este programa')).toBeInTheDocument();
  expect(assign).not.toHaveBeenCalled();
});
