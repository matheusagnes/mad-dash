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

describe('ConnectionForm', () => {
  it('shows engine-conditional fields', async () => {
    const user = userEvent.setup();
    renderWithProviders(<ConnectionForm />);

    // mysql (default): network + credential fields, port seeded with 3306
    expect(screen.getByLabelText('Host')).toBeInTheDocument();
    expect(screen.getByLabelText('Usuário')).toBeInTheDocument();
    expect(screen.getByLabelText('Senha')).toBeInTheDocument();
    expect(screen.getByLabelText('Porta')).toHaveValue('3306');

    // pgsql: untouched port follows the engine default
    await user.click(screen.getByRole('radio', { name: 'PostgreSQL' }));
    expect(screen.getByLabelText('Porta')).toHaveValue('5432');

    // sqlite: only the file path — no host/credentials
    await user.click(screen.getByRole('radio', { name: 'SQLite' }));
    expect(screen.getByLabelText('Caminho do arquivo')).toBeInTheDocument();
    expect(screen.queryByLabelText('Host')).not.toBeInTheDocument();
    expect(screen.queryByLabelText('Porta')).not.toBeInTheDocument();
    expect(screen.queryByLabelText('Usuário')).not.toBeInTheDocument();
    expect(screen.queryByLabelText('Senha')).not.toBeInTheDocument();

    // back to mysql: network fields return
    await user.click(screen.getByRole('radio', { name: 'MySQL' }));
    expect(screen.getByLabelText('Host')).toBeInTheDocument();
    expect(screen.getByLabelText('Porta')).toHaveValue('3306');
  });

  it('edit: leaving the secret blank keeps it — password key is NOT sent', async () => {
    const user = userEvent.setup();
    const dataSource = makeDatasource({ hasPassword: true });
    let captured: Record<string, unknown> | null = null;

    server.use(
      http.patch('*/api/v1/datasources/:ulid', async ({ request }) => {
        captured = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json({ data: { ...dataSource, name: 'Renomeada' } });
      }),
    );

    renderWithProviders(<ConnectionForm dataSource={dataSource} />);

    // Stored secret shows the "saved" placeholder state
    expect(screen.getByLabelText('Senha')).toHaveAttribute('placeholder', '•••••••• (senha salva)');

    const name = screen.getByLabelText('Nome');
    await user.clear(name);
    await user.type(name, 'Renomeada');
    await user.click(screen.getByRole('button', { name: 'Salvar alterações' }));

    await waitFor(() => expect(captured).not.toBeNull());
    expect(captured).not.toHaveProperty('password');
    expect(captured).toMatchObject({
      name: 'Renomeada',
      engine: 'mysql',
      host: 'db.acme.com',
      port: 3306,
      readOnly: true,
    });
  });

  it('tries what was typed without creating it, and forgets the answer when it changes', async () => {
    const user = userEvent.setup();
    const sent: Array<[string, unknown]> = [];
    server.use(
      http.post('*/api/v1/datasources/test', async ({ request }) => {
        sent.push([new URL(request.url).pathname, await request.json()]);
        return HttpResponse.json({
          data: {
            ok: false,
            version: null,
            latencyMs: null,
            steps: [
              { step: 'dns', ok: true, ms: 1, message: 'IP 10.0.0.9' },
              { step: 'tcp', ok: false, ms: 5, reason: 'connection_refused', message: 'Refused' },
            ],
          },
        });
      }),
    );
    renderWithProviders(<ConnectionForm />);
    const test = screen.getByRole('button', { name: 'Testar conexão' });
    await user.click(test);
    expect(sent).toEqual([]); // it says first what is missing

    await user.type(screen.getByLabelText('Nome'), 'Loja');
    await user.type(screen.getByLabelText('Host'), '10.0.0.9');
    await user.type(screen.getByLabelText('Banco de dados'), 'loja');
    await user.type(screen.getByLabelText('Usuário'), 'leitor');
    await user.type(screen.getByLabelText('Senha'), 'segredo');
    await user.click(test);
    expect(await screen.findByText(/Conexão recusada/)).toBeInTheDocument();
    expect(sent).toHaveLength(1);
    expect(sent[0]).toMatchObject(['/api/v1/datasources/test', { password: 'segredo' }]);

    await user.type(screen.getByLabelText('Senha'), '2');
    expect(screen.queryByText(/Conexão recusada/)).not.toBeInTheDocument();
  });

  it('edit: asks for the password again when the connection goes to another server', async () => {
    const user = userEvent.setup();
    server.use(
      http.patch('*/api/v1/datasources/:ulid', () =>
        HttpResponse.json(
          {
            error: { code: 'validation.failed', message: 'x', details: { password: ['required'] } },
          },
          { status: 422 },
        ),
      ),
    );
    renderWithProviders(<ConnectionForm dataSource={makeDatasource({ hasPassword: true })} />);
    await user.type(screen.getByLabelText('Host'), '.br');
    await user.click(screen.getByRole('button', { name: 'Salvar alterações' }));

    expect(
      await screen.findByText('O servidor ou a proteção da conexão mudou. Digite de novo.'),
    ).toBeInTheDocument();
    expect(screen.getByLabelText('Senha')).toBeInvalid();
  });

  it('edit: a typed password IS sent', async () => {
    const user = userEvent.setup();
    const dataSource = makeDatasource({ hasPassword: true });
    let captured: Record<string, unknown> | null = null;

    server.use(
      http.patch('*/api/v1/datasources/:ulid', async ({ request }) => {
        captured = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json({ data: dataSource });
      }),
    );

    renderWithProviders(<ConnectionForm dataSource={dataSource} />);

    await user.type(screen.getByLabelText('Senha'), 's3cret!');
    await user.click(screen.getByRole('button', { name: 'Salvar alterações' }));

    await waitFor(() => expect(captured).not.toBeNull());
    expect(captured).toMatchObject({ password: 's3cret!' });
  });
});
