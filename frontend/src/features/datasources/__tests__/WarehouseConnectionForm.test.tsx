import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { ConnectionForm } from '../components/ConnectionForm';
import { humanBytes } from '../components/CredentialField';
import { makeDatasource } from './fixtures';
import { renderWithProviders } from './test-utils';

const server = setupTestServer();

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

const SERVICE_ACCOUNT = JSON.stringify({
  type: 'service_account',
  project_id: 'acme-analytics',
  client_email: 'mad-dash@acme-analytics.iam.gserviceaccount.com',
  private_key: '-----BEGIN PRIVATE KEY-----\nMIIE...\n-----END PRIVATE KEY-----\n',
});

const PRIVATE_KEY = '-----BEGIN PRIVATE KEY-----\nMIIEvQIBADANBg...\n-----END PRIVATE KEY-----\n';

describe('ConnectionForm — BigQuery', () => {
  it('replaces the host/port/SSH block with the warehouse fields', async () => {
    const user = userEvent.setup();
    renderWithProviders(<ConnectionForm />);

    expect(screen.getByLabelText('Host')).toBeInTheDocument();

    await user.click(screen.getByRole('radio', { name: 'BigQuery' }));

    // BigQuery is ONE global API keyed by project — there is no host to reach,
    // nothing to tunnel to, and no password.
    expect(screen.queryByLabelText('Host')).not.toBeInTheDocument();
    expect(screen.queryByLabelText('Porta')).not.toBeInTheDocument();
    expect(screen.queryByLabelText('Senha')).not.toBeInTheDocument();
    expect(screen.queryByText('Túnel SSH')).not.toBeInTheDocument();

    expect(screen.getByLabelText('Projeto (GCP)')).toBeInTheDocument();
    expect(screen.getByLabelText('Dataset')).toBeInTheDocument();
    expect(screen.getByLabelText('Localização')).toBeInTheDocument();
    expect(screen.getByLabelText('Limite de bytes por consulta')).toBeInTheDocument();
    expect(screen.getByLabelText('Credencial da conta de serviço (JSON)')).toBeInTheDocument();

    // The connector has no server-side read-only mode; the UI says so instead
    // of letting someone assume the switch below covers it.
    expect(screen.getByText(/não têm modo somente leitura no servidor/)).toBeInTheDocument();
  });

  it('shows the cost cap as a human size while it is typed', async () => {
    const user = userEvent.setup();
    renderWithProviders(<ConnectionForm />);

    await user.click(screen.getByRole('radio', { name: 'BigQuery' }));
    await user.type(screen.getByLabelText('Limite de bytes por consulta'), '21474836480');

    // BigQuery bills scanned bytes, so this readout is what turns an opaque
    // number into a budget decision.
    expect(screen.getByText(/Limite por consulta: 20 GB/)).toBeInTheDocument();
  });

  it('masks the credential once it is pasted, and can clear it', async () => {
    const user = userEvent.setup();
    renderWithProviders(<ConnectionForm />);

    await user.click(screen.getByRole('radio', { name: 'BigQuery' }));

    const field = screen.getByLabelText('Credencial da conta de serviço (JSON)');
    await user.click(field);
    await user.paste(SERVICE_ACCOUNT);

    // A live secret must not stay legible in the DOM after it is loaded.
    await waitFor(() =>
      expect(
        screen.queryByLabelText('Credencial da conta de serviço (JSON)'),
      ).not.toBeInTheDocument(),
    );
    expect(screen.getByText(/Credencial carregada/)).toBeInTheDocument();
    expect(document.body.textContent).not.toContain('BEGIN PRIVATE KEY');

    await user.click(screen.getByRole('button', { name: 'Remover' }));
    expect(screen.getByLabelText('Credencial da conta de serviço (JSON)')).toHaveValue('');
  });

  it('loads the credential from an uploaded key file', async () => {
    const user = userEvent.setup();
    renderWithProviders(<ConnectionForm />);

    await user.click(screen.getByRole('radio', { name: 'BigQuery' }));

    await user.upload(
      screen.getByLabelText('Enviar arquivo'),
      new File([SERVICE_ACCOUNT], 'key.json', { type: 'application/json' }),
    );

    await waitFor(() => expect(screen.getByText(/Credencial carregada/)).toBeInTheDocument());
  });

  it('refuses to save without a credential', async () => {
    const user = userEvent.setup();
    renderWithProviders(<ConnectionForm />);

    await user.click(screen.getByRole('radio', { name: 'BigQuery' }));
    await user.type(screen.getByLabelText('Nome'), 'Warehouse');
    await user.type(screen.getByLabelText('Dataset'), 'analytics');
    await user.click(screen.getByRole('button', { name: /Criar/ }));

    expect(await screen.findByText('Envie ou cole o JSON da conta de serviço')).toBeInTheDocument();
  });

  it('sends the engine fields inside the options json and the key as credentials', async () => {
    const user = userEvent.setup();
    let body: Record<string, unknown> | null = null;

    server.use(
      http.post('*/api/v1/datasources', async ({ request }) => {
        body = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json(
          { data: makeDatasource({ engine: 'bigquery', hasCredentials: true }) },
          { status: 201 },
        );
      }),
    );

    renderWithProviders(<ConnectionForm />);

    await user.click(screen.getByRole('radio', { name: 'BigQuery' }));
    await user.type(screen.getByLabelText('Nome'), 'Warehouse');
    await user.type(screen.getByLabelText('Projeto (GCP)'), 'acme-analytics');
    await user.type(screen.getByLabelText('Dataset'), 'analytics');
    await user.type(screen.getByLabelText('Localização'), 'US');
    await user.type(screen.getByLabelText('Limite de bytes por consulta'), '1073741824');
    await user.click(screen.getByLabelText('Credencial da conta de serviço (JSON)'));
    await user.paste(SERVICE_ACCOUNT);
    await user.click(screen.getByRole('button', { name: /Criar/ }));

    await waitFor(() => expect(body).not.toBeNull());
    expect(body).toMatchObject({
      engine: 'bigquery',
      database: 'analytics',
      mode: 'direct',
      // No host, no port, no username: BigQuery has none of them.
      host: null,
      port: null,
      username: null,
      credentials: SERVICE_ACCOUNT,
      options: {
        project_id: 'acme-analytics',
        location: 'US',
        max_bytes_billed: 1073741824,
      },
    });
    // BigQuery authenticates with the key file alone.
    expect(body).not.toHaveProperty('password');
  });

  it('edit: seeds the options and keeps a stored credential when left blank', async () => {
    const user = userEvent.setup();
    let body: Record<string, unknown> | null = null;

    const dataSource = makeDatasource({
      engine: 'bigquery',
      host: null,
      port: null,
      username: null,
      database: 'analytics',
      hasPassword: false,
      hasCredentials: true,
      options: { project_id: 'acme-analytics', location: 'EU', max_bytes_billed: 500 },
    });

    server.use(
      http.patch('*/api/v1/datasources/:ulid', async ({ request }) => {
        body = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json({ data: dataSource });
      }),
    );

    renderWithProviders(<ConnectionForm dataSource={dataSource} />);

    expect(screen.getByLabelText('Projeto (GCP)')).toHaveValue('acme-analytics');
    expect(screen.getByLabelText('Localização')).toHaveValue('EU');
    expect(screen.getByLabelText('Limite de bytes por consulta')).toHaveValue('500');
    expect(screen.getByLabelText('Credencial da conta de serviço (JSON)')).toHaveAttribute(
      'placeholder',
      '•••••••• (credencial salva)',
    );

    await user.click(screen.getByRole('button', { name: /Salvar/ }));

    await waitFor(() => expect(body).not.toBeNull());
    // Same secret semantics as the password: a blank field keeps the stored
    // credential, so the key is simply absent from the payload.
    expect(body).not.toHaveProperty('credentials');
  });
});

describe('ConnectionForm — Snowflake', () => {
  it('shows the account, warehouse and role fields', async () => {
    const user = userEvent.setup();
    renderWithProviders(<ConnectionForm />);

    await user.click(screen.getByRole('radio', { name: 'Snowflake' }));

    expect(screen.getByLabelText('Identificador da conta')).toBeInTheDocument();
    expect(screen.getByLabelText('Usuário')).toBeInTheDocument();
    expect(screen.getByLabelText('Banco de dados')).toBeInTheDocument();
    expect(screen.getByLabelText('Schema')).toBeInTheDocument();
    expect(screen.getByLabelText('Warehouse')).toBeInTheDocument();
    expect(screen.getByLabelText('Role')).toBeInTheDocument();
    expect(screen.getByLabelText('Chave privada RSA')).toBeInTheDocument();
    expect(screen.getByLabelText('Senha da chave privada')).toBeInTheDocument();

    // BigQuery's fields never leak into it.
    expect(screen.queryByLabelText('Projeto (GCP)')).not.toBeInTheDocument();
    expect(screen.queryByLabelText('Porta')).not.toBeInTheDocument();

    // The case rule is the one thing that silently breaks a Snowflake setup.
    expect(screen.getByText(/converte nomes sem aspas para MAIÚSCULAS/)).toBeInTheDocument();
  });

  it('sends the account as the host and the key as credentials', async () => {
    const user = userEvent.setup();
    let body: Record<string, unknown> | null = null;

    server.use(
      http.post('*/api/v1/datasources', async ({ request }) => {
        body = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json(
          { data: makeDatasource({ engine: 'snowflake', hasCredentials: true }) },
          { status: 201 },
        );
      }),
    );

    renderWithProviders(<ConnectionForm />);

    await user.click(screen.getByRole('radio', { name: 'Snowflake' }));
    await user.type(screen.getByLabelText('Nome'), 'Warehouse');
    await user.type(screen.getByLabelText('Identificador da conta'), 'myorg-myaccount');
    await user.type(screen.getByLabelText('Usuário'), 'MAD_DASH');
    await user.type(screen.getByLabelText('Banco de dados'), 'ANALYTICS');
    await user.type(screen.getByLabelText('Schema'), 'PUBLIC');
    await user.type(screen.getByLabelText('Warehouse'), 'BI_WH');
    await user.type(screen.getByLabelText('Role'), 'MAD_DASH_READER');
    await user.click(screen.getByLabelText('Chave privada RSA'));
    await user.paste(PRIVATE_KEY);
    await user.type(screen.getByLabelText('Senha da chave privada'), 'pass');
    await user.click(screen.getByRole('button', { name: /Criar/ }));

    await waitFor(() => expect(body).not.toBeNull());
    expect(body).toMatchObject({
      engine: 'snowflake',
      mode: 'direct',
      host: 'myorg-myaccount',
      // The SQL API is HTTPS-only; there is no port to configure.
      port: null,
      username: 'MAD_DASH',
      database: 'ANALYTICS',
      // The payload trims the pasted text; a PEM is unaffected by it.
      credentials: PRIVATE_KEY.trim(),
      // `password` carries the PASSPHRASE of an encrypted private key.
      password: 'pass',
      options: { schema: 'PUBLIC', warehouse: 'BI_WH', role: 'MAD_DASH_READER' },
    });
  });

  it('requires the account, the user and the key', async () => {
    const user = userEvent.setup();
    renderWithProviders(<ConnectionForm />);

    await user.click(screen.getByRole('radio', { name: 'Snowflake' }));
    await user.type(screen.getByLabelText('Nome'), 'Warehouse');
    await user.type(screen.getByLabelText('Banco de dados'), 'ANALYTICS');
    await user.click(screen.getByRole('button', { name: /Criar/ }));

    expect(await screen.findByText('Informe o identificador da conta')).toBeInTheDocument();
    expect(screen.getByText('Informe o usuário')).toBeInTheDocument();
    expect(screen.getByText('Envie ou cole a chave privada')).toBeInTheDocument();
  });
});

describe('humanBytes', () => {
  it('renders a byte count the way an invoice would', () => {
    expect(humanBytes(0)).toBe('0 B');
    expect(humanBytes(1024)).toBe('1 KB');
    expect(humanBytes(1288490188)).toBe('1.2 GB');
    expect(humanBytes(21474836480)).toBe('20 GB');
  });
});
