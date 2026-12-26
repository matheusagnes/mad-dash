import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { ConnectionForm } from '../components/ConnectionForm';
import { makeDatasource } from './fixtures';
import { renderWithProviders } from './test-utils';

const server = setupTestServer();
const CERTIFICATE = '-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----';
const KEY = '-----BEGIN PRIVATE KEY-----\nMIIC\n-----END PRIVATE KEY-----';

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

const choose = async (user: ReturnType<typeof userEvent.setup>, name: string) => {
  await user.click(screen.getByRole('combobox', { name: 'SSL' }));
  await user.click(await screen.findByRole('option', { name }));
};

describe('ConnectionForm: SSL of PostgreSQL and MySQL', () => {
  it('asks only for the certificates that the mode has a use for', async () => {
    const user = userEvent.setup();
    renderWithProviders(<ConnectionForm />);
    expect(screen.queryByLabelText('Certificado da autoridade (CA)')).not.toBeInTheDocument();
    await choose(user, 'Sempre, sem conferir o certificado');
    expect(screen.queryByLabelText('Certificado da autoridade (CA)')).not.toBeInTheDocument();
    expect(screen.getByLabelText('Certificado do cliente (opcional)')).toBeInTheDocument();
    expect(screen.queryByLabelText('Chave privada do cliente')).not.toBeInTheDocument();
    await user.click(screen.getByRole('radio', { name: 'PostgreSQL' }));
    await choose(user, 'Sempre, conferindo a autoridade e o host');
    expect(screen.getByLabelText('Certificado da autoridade (CA)')).toBeInTheDocument();
    await user.click(screen.getByRole('radio', { name: 'SQL Server' }));
    expect(screen.queryByRole('combobox', { name: 'SSL' })).not.toBeInTheDocument();
  });

  it('sends the certificates as options and the key as a secret, and shows what is wrong beside it', async () => {
    const user = userEvent.setup();
    let body: Record<string, unknown> | null = null;
    server.use(
      http.patch('*/api/v1/datasources/:ulid', async ({ request }) => {
        body = (await request.json()) as Record<string, unknown>;
        const error = {
          code: 'datasource.invalid',
          message: 'No.',
          details: { reason: 'ssl_pair' },
        };
        return HttpResponse.json({ error }, { status: 422 });
      }),
    );
    renderWithProviders(
      <ConnectionForm
        dataSource={makeDatasource({
          engine: 'pgsql',
          options: { ssl_mode: 'verify-full', ssl_ca: CERTIFICATE },
        })}
      />,
    );
    expect(screen.getByLabelText('Certificado da autoridade (CA)')).toHaveValue(CERTIFICATE);
    await user.click(screen.getByLabelText('Certificado do cliente (opcional)'));
    await user.paste(CERTIFICATE);
    await user.click(screen.getByRole('button', { name: /Salvar/ }));
    expect(await screen.findByText('Envie ou cole a chave privada')).toBeInTheDocument();
    expect(body).toBeNull();

    await user.click(screen.getByLabelText('Chave privada do cliente'));
    await user.paste(KEY);
    expect(screen.queryByDisplayValue(/PRIVATE KEY/)).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: /Salvar/ }));
    await waitFor(() => expect(body).not.toBeNull());
    expect(body).toMatchObject({
      credentials: KEY,
      options: { ssl_mode: 'verify-full', ssl_ca: CERTIFICATE, ssl_cert: CERTIFICATE },
    });
    expect(await screen.findByText(/não formam um par/)).toBeInTheDocument();
  });

  it('keeps the stored key without asking for it', () => {
    renderWithProviders(
      <ConnectionForm
        dataSource={makeDatasource({
          engine: 'mysql',
          hasCredentials: true,
          options: { ssl_mode: 'require', ssl_cert: CERTIFICATE },
        })}
      />,
    );
    expect(screen.getByLabelText('Chave privada do cliente')).toHaveAttribute(
      'placeholder',
      '•••••••• (credencial salva)',
    );
  });
});
