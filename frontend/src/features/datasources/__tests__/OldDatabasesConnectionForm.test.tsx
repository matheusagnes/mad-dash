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

describe('ConnectionForm — Trino', () => {
  it('starts with HTTPS, and moves the port with it', async () => {
    const user = userEvent.setup();
    const sent = takesTheConnection();
    renderWithProviders(<ConnectionForm />);

    await user.click(screen.getByRole('radio', { name: 'Trino / Starburst' }));
    expect(screen.getByLabelText('Porta')).toHaveValue('8443');
    await user.click(screen.getByLabelText('Usar HTTPS'));
    expect(screen.getByLabelText('Porta')).toHaveValue('8080');
    await user.click(screen.getByLabelText('Usar HTTPS'));
    await user.type(screen.getByLabelText('Nome'), 'Lago');
    await user.type(screen.getByLabelText('Host'), 'trino.acme.com');
    await user.type(screen.getByLabelText('Catálogo'), 'hive');
    await user.type(screen.getByLabelText('Usuário'), 'leitura');
    await user.type(screen.getByLabelText('Schema'), 'vendas');
    await user.click(screen.getByRole('button', { name: /Criar/ }));

    await waitFor(() => expect(sent.body).toBeDefined());
    expect(sent.body).toMatchObject({
      engine: 'trino',
      port: 8443,
      database: 'hive',
      options: { secure: true, schema: 'vendas' },
    });

    // The other engine over HTTP keeps its own default.
    await user.click(screen.getByRole('radio', { name: 'ClickHouse' }));
    expect(screen.getByLabelText('Usar HTTPS')).not.toBeChecked();
  });
});

describe('ConnectionForm — Athena, Databricks and Spark', () => {
  it('asks for the key of Athena, and for no host', async () => {
    const user = userEvent.setup();
    const sent = takesTheConnection();
    renderWithProviders(<ConnectionForm />);

    await user.click(screen.getByRole('radio', { name: 'Amazon Athena' }));
    expect(screen.queryByLabelText('Host')).not.toBeInTheDocument();
    await user.type(screen.getByLabelText('Nome'), 'Lago');
    await user.type(screen.getByLabelText('Banco de dados'), 'vendas');
    await user.click(screen.getByRole('button', { name: /Criar/ }));
    expect(await screen.findByText('Informe a região')).toBeInTheDocument();
    expect(screen.getByText('Informe a chave secreta')).toBeInTheDocument();

    await user.type(screen.getByLabelText('Região da AWS'), 'sa-east-1');
    await user.type(screen.getByLabelText('ID da chave de acesso'), 'AKIAEXAMPLE');
    await user.type(screen.getByLabelText('Chave secreta'), 'segredo');
    await user.type(screen.getByLabelText('Workgroup'), 'bi');
    await user.click(screen.getByRole('button', { name: /Criar/ }));

    await waitFor(() => expect(sent.body).toBeDefined());
    expect(sent.body).toMatchObject({
      engine: 'athena',
      mode: 'direct',
      host: null,
      port: null,
      username: 'AKIAEXAMPLE',
      password: 'segredo',
      options: { location: 'sa-east-1', warehouse: 'bi', results: '' },
    });
  });

  it('does not ask again for a token of Databricks that is stored', async () => {
    const user = userEvent.setup();
    let body: Record<string, unknown> | undefined;
    server.use(
      http.patch('*/api/v1/datasources/:ulid', async ({ request }) => {
        body = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json({ data: makeDatasource() });
      }),
    );
    renderWithProviders(
      <ConnectionForm
        dataSource={makeDatasource({
          engine: 'databricks',
          host: 'adb-1.2.azuredatabricks.net',
          username: null,
          hasPassword: true,
          options: { warehouse: 'abc', schema: 'vendas' },
        })}
      />,
    );

    await user.click(screen.getByRole('button', { name: /Salvar/ }));
    await waitFor(() => expect(body).toBeDefined());
    expect(body).toMatchObject({ username: null, options: { warehouse: 'abc', schema: 'vendas' } });
    expect(body).not.toHaveProperty('password');
  });

  it('keeps the port of Spark when TLS is turned on', async () => {
    const user = userEvent.setup();
    renderWithProviders(<ConnectionForm />);

    await user.click(screen.getByRole('radio', { name: 'Apache Spark' }));
    expect(screen.getByLabelText('Porta')).toHaveValue('10000');
    await user.click(screen.getByLabelText('Usar TLS'));
    expect(screen.getByLabelText('Porta')).toHaveValue('10000');
  });
});

describe('ConnectionForm — MongoDB', () => {
  it('asks for no port when the DNS has the servers, and may have no user', async () => {
    const user = userEvent.setup();
    const sent = takesTheConnection();
    renderWithProviders(<ConnectionForm />);

    await user.click(screen.getByRole('radio', { name: 'MongoDB' }));
    expect(screen.getByLabelText('Porta')).toHaveValue('27017');
    await user.type(screen.getByLabelText('Nome'), 'Loja');
    await user.type(screen.getByLabelText('Host'), 'loja.abc.mongodb.net');
    await user.type(screen.getByLabelText('Banco de dados'), 'loja');
    await user.type(screen.getByLabelText('Banco do usuário'), 'contas');
    await user.click(screen.getByLabelText('Tipo de endereço'));
    await user.click(await screen.findByRole('option', { name: 'mongodb+srv' }));
    expect(screen.queryByLabelText('Porta')).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: /Criar/ }));

    await waitFor(() => expect(sent.body).toBeDefined());
    expect(sent.body).toMatchObject({
      engine: 'mongodb',
      port: null,
      username: null,
      options: { ssl_mode: 'prefer', srv: true, auth_database: 'contas' },
    });
  });
});

describe('ConnectionForm — Oracle and Firebird', () => {
  it('sends the kind of name and the schema of Oracle, without encryption by default', async () => {
    const user = userEvent.setup();
    const sent = takesTheConnection();
    renderWithProviders(<ConnectionForm />);

    await user.click(screen.getByRole('radio', { name: 'Oracle' }));
    expect(screen.getByLabelText('Porta')).toHaveValue('1521');
    await user.type(screen.getByLabelText('Nome'), 'ERP');
    await user.type(screen.getByLabelText('Host'), 'erp.acme.com');
    await user.type(screen.getByLabelText('Banco de dados'), 'ORCL');
    await user.type(screen.getByLabelText('Usuário'), 'leitura');
    await user.type(screen.getByLabelText('Schema'), 'TOTVS');
    await user.click(screen.getByRole('button', { name: /Criar/ }));

    await waitFor(() => expect(sent.body).toBeDefined());
    expect(sent.body).toMatchObject({
      engine: 'oracle',
      port: 1521,
      database: 'ORCL',
      options: { name_type: 'service', schema: 'TOTVS', ssl_mode: 'disable' },
    });
  });

  it('asks where the file of Firebird is and which role to use', async () => {
    const user = userEvent.setup();
    const sent = takesTheConnection();
    renderWithProviders(<ConnectionForm />);

    await user.click(screen.getByRole('radio', { name: 'Oracle' }));
    await user.click(screen.getByRole('radio', { name: 'Firebird' }));
    expect(screen.getByLabelText('Caracteres')).toHaveTextContent('Automático');
    expect(screen.getByLabelText('Porta')).toHaveValue('3050');
    await user.type(screen.getByLabelText('Nome'), 'ERP');
    await user.type(screen.getByLabelText('Host'), 'erp.acme.com');
    await user.type(screen.getByLabelText('Caminho ou apelido do banco'), 'C:\\dados\\erp.fdb');
    await user.type(screen.getByLabelText('Usuário'), 'leitura');
    await user.type(screen.getByLabelText('Role'), 'RELATORIOS');
    await user.click(screen.getByRole('button', { name: /Criar/ }));

    await waitFor(() => expect(sent.body).toBeDefined());
    expect(sent.body).toMatchObject({
      engine: 'firebird',
      port: 3050,
      database: 'C:\\dados\\erp.fdb',
      options: { role: 'RELATORIOS' },
    });
    expect(sent.body?.options).not.toHaveProperty('charset');
  });

  it('keeps the character set that was chosen for Firebird', async () => {
    const user = userEvent.setup();
    let body: Record<string, unknown> | undefined;
    server.use(
      http.patch('*/api/v1/datasources/:ulid', async ({ request }) => {
        body = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json({ data: makeDatasource() });
      }),
    );
    renderWithProviders(
      <ConnectionForm
        dataSource={makeDatasource({ engine: 'firebird', options: { charset: 'WIN1252' } })}
      />,
    );

    expect(screen.getByLabelText('Caracteres')).toHaveTextContent('Windows-1252');
    await user.click(screen.getByRole('button', { name: /Salvar/ }));

    await waitFor(() => expect(body).toBeDefined());
    expect(body).toMatchObject({ options: { charset: 'WIN1252' } });
  });
});
