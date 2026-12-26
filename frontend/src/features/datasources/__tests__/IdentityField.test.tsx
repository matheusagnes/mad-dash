import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { makeMembership } from '@/features/usage/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import { ConnectionForm } from '../components/ConnectionForm';
import { makeDatasource } from './fixtures';
import { renderWithProviders } from './test-utils';

const server = setupTestServer();

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

const installation = (role: 'admin' | 'viewer', hosts: string[]) =>
  server.use(
    http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: makeMembership(role) })),
    http.get('*/api/v1/datasources/identity', () => HttpResponse.json({ data: { hosts } })),
  );

describe('ConnectionForm: the identity of the server', () => {
  it('takes the place of the password, and checks the certificate', async () => {
    const user = userEvent.setup();
    let body: Record<string, unknown> | null = null;
    installation('admin', ['*.eu-west-1.rds.amazonaws.com']);
    server.use(
      http.post('*/api/v1/datasources', async ({ request }) => {
        body = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json(
          {
            error: {
              code: 'datasource.invalid',
              message: 'No.',
              details: { reason: 'identity_closed' },
            },
          },
          { status: 422 },
        );
      }),
    );
    renderWithProviders(<ConnectionForm />);
    await user.click(await screen.findByRole('combobox', { name: 'Como entra' }));
    await user.click(
      await screen.findByRole('option', { name: 'Com a identidade deste servidor na AWS' }),
    );
    expect(screen.queryByLabelText('Senha')).not.toBeInTheDocument();
    expect(screen.getByText(/rds\.amazonaws\.com/)).toBeInTheDocument();

    await user.type(screen.getByLabelText('Nome'), 'Loja');
    await user.type(screen.getByLabelText('Host'), 'db.example.com');
    await user.type(screen.getByLabelText('Banco de dados'), 'shop');
    await user.type(screen.getByLabelText('Usuário'), 'reader');
    await user.click(screen.getByRole('button', { name: 'Criar conexão' }));
    await waitFor(() =>
      expect(body).toMatchObject({
        mode: 'direct',
        options: { cloud_identity: 'aws', ssl_mode: 'verify-full' },
      }),
    );
    expect(body).not.toHaveProperty('password');
    expect(await screen.findByText(/não entra neste servidor/)).toBeInTheDocument();
  });

  it('is not offered where the installation has none, nor for an engine without one', async () => {
    const user = userEvent.setup();
    installation('admin', ['db.example.com']);
    renderWithProviders(<ConnectionForm />);
    expect(await screen.findByRole('combobox', { name: 'Como entra' })).toBeInTheDocument();
    await user.click(screen.getByRole('radio', { name: 'ClickHouse' }));
    expect(screen.queryByRole('combobox', { name: 'Como entra' })).not.toBeInTheDocument();
  });

  it('is only read by who is not an administrator', async () => {
    installation('viewer', []);
    renderWithProviders(
      <ConnectionForm
        dataSource={makeDatasource({
          engine: 'pgsql',
          options: { cloud_identity: 'azure', ssl_mode: 'verify-full' },
        })}
      />,
    );
    expect(await screen.findByRole('combobox', { name: 'Como entra' })).toBeDisabled();
  });
});
