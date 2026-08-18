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

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

describe('ConnectionForm — SQL Server', () => {
  it('offers the engine, seeds port 1433 and shows the TLS switches', async () => {
    const user = userEvent.setup();
    renderWithProviders(<ConnectionForm />);

    // The TLS switches belong to sqlsrv only.
    expect(screen.queryByLabelText('Criptografar conexão')).not.toBeInTheDocument();

    await user.click(screen.getByRole('radio', { name: 'SQL Server' }));

    expect(screen.getByLabelText('Porta')).toHaveValue('1433');
    expect(screen.getByLabelText('Host')).toBeInTheDocument();
    expect(screen.getByLabelText('Criptografar conexão')).toBeChecked();
    expect(screen.getByLabelText('Confiar no certificado do servidor')).not.toBeChecked();

    // Leaving the engine hides them again.
    await user.click(screen.getByRole('radio', { name: 'MySQL' }));
    expect(screen.queryByLabelText('Criptografar conexão')).not.toBeInTheDocument();
    expect(screen.getByLabelText('Porta')).toHaveValue('3306');
  });

  it('sends the TLS switches inside the options json', async () => {
    const user = userEvent.setup();
    let body: Record<string, unknown> | null = null;

    server.use(
      http.post('*/api/v1/datasources', async ({ request }) => {
        body = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json({ data: makeDatasource({ engine: 'sqlsrv' }) }, { status: 201 });
      }),
    );

    renderWithProviders(<ConnectionForm />);

    await user.click(screen.getByRole('radio', { name: 'SQL Server' }));
    await user.type(screen.getByLabelText('Nome'), 'Reporting');
    await user.type(screen.getByLabelText('Host'), 'sql.acme.com');
    await user.type(screen.getByLabelText('Banco de dados'), 'Reporting');
    await user.type(screen.getByLabelText('Usuário'), 'reader');
    await user.click(screen.getByLabelText('Confiar no certificado do servidor'));
    await user.click(screen.getByRole('button', { name: /Criar/ }));

    await waitFor(() => expect(body).not.toBeNull());
    expect(body).toMatchObject({
      engine: 'sqlsrv',
      port: 1433,
      options: { encrypt: true, trust_server_certificate: true },
    });
  });

  it('edit: seeds the switches from the stored options', () => {
    renderWithProviders(
      <ConnectionForm
        dataSource={makeDatasource({
          engine: 'sqlsrv',
          port: 1433,
          options: { encrypt: false, trust_server_certificate: true },
        })}
      />,
    );

    expect(screen.getByLabelText('Criptografar conexão')).not.toBeChecked();
    expect(screen.getByLabelText('Confiar no certificado do servidor')).toBeChecked();
  });
});
