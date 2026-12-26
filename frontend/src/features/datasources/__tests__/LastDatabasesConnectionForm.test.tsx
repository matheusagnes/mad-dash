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

function takesTheConnection() {
  const sent: { body?: Record<string, unknown> } = {};
  server.use(
    http.post('*/api/v1/datasources', async ({ request }) => {
      sent.body = (await request.json()) as Record<string, unknown>;
      return HttpResponse.json({ data: makeDatasource() }, { status: 201 });
    }),
  );
  return sent;
}

describe('ConnectionForm — Druid, Vertica and SAP ASE', () => {
  it('asks no database and no user of Druid', async () => {
    const user = userEvent.setup();
    const sent = takesTheConnection();
    renderWithProviders(<ConnectionForm />);

    await user.click(screen.getByRole('radio', { name: 'Apache Druid' }));
    expect(screen.queryByLabelText('Banco de dados')).not.toBeInTheDocument();
    expect(screen.getByLabelText('Porta')).toHaveValue('9088');
    await user.click(screen.getByLabelText('Usar HTTPS'));
    expect(screen.getByLabelText('Porta')).toHaveValue('8888');
    await user.type(screen.getByLabelText('Nome'), 'Eventos');
    await user.type(screen.getByLabelText('Host'), 'druid.acme.com');
    await user.click(screen.getByRole('button', { name: /Criar/ }));

    await waitFor(() => expect(sent.body).toBeDefined());
    expect(sent.body).toMatchObject({
      engine: 'druid',
      port: 8888,
      database: 'druid',
      username: null,
      options: { secure: false },
    });

    // The name of its database is of no use to another one.
    await user.click(screen.getByRole('radio', { name: 'PostgreSQL' }));
    expect(screen.getByLabelText('Banco de dados')).toHaveValue('');
  });

  it('asks the schema and the certificates of Vertica', async () => {
    const user = userEvent.setup();
    const sent = takesTheConnection();
    renderWithProviders(<ConnectionForm />);

    await user.click(screen.getByRole('radio', { name: 'Vertica' }));
    await user.type(screen.getByLabelText('Nome'), 'DW');
    await user.type(screen.getByLabelText('Host'), 'dw.acme.com');
    await user.type(screen.getByLabelText('Banco de dados'), 'vendas');
    await user.type(screen.getByLabelText('Usuário'), 'leitura');
    await user.type(screen.getByLabelText('Schema'), 'mart');
    await user.click(screen.getByRole('button', { name: /Criar/ }));

    await waitFor(() => expect(sent.body).toBeDefined());
    expect(sent.body).toMatchObject({
      engine: 'vertica',
      port: 5433,
      options: { ssl_mode: 'prefer', schema: 'mart' },
    });
  });

  it('protects the connection to SAP ASE until somebody says otherwise', async () => {
    const user = userEvent.setup();
    const sent = takesTheConnection();
    renderWithProviders(<ConnectionForm />);

    await user.click(screen.getByRole('radio', { name: 'SAP ASE (Sybase)' }));
    expect(screen.getByLabelText('Criptografar conexão')).toBeChecked();
    await user.type(screen.getByLabelText('Nome'), 'ERP');
    await user.type(screen.getByLabelText('Host'), 'erp.acme.com');
    await user.type(screen.getByLabelText('Banco de dados'), 'vendas');
    await user.type(screen.getByLabelText('Usuário'), 'leitura');
    await user.click(screen.getByLabelText('Criptografar conexão'));
    await user.click(screen.getByRole('button', { name: /Criar/ }));

    await waitFor(() => expect(sent.body).toBeDefined());
    expect(sent.body).toMatchObject({
      engine: 'sybase',
      port: 5000,
      options: { encrypt: false, trust_server_certificate: false },
    });
  });
});
