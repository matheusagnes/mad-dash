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

describe('ConnectionForm — ClickHouse', () => {
  it('offers the engine, seeds port 8123 and shows the HTTPS switch', async () => {
    const user = userEvent.setup();
    renderWithProviders(<ConnectionForm />);

    // The HTTPS switch belongs to clickhouse only.
    expect(screen.queryByLabelText('Usar HTTPS')).not.toBeInTheDocument();

    await user.click(screen.getByRole('radio', { name: 'ClickHouse' }));

    expect(screen.getByLabelText('Porta')).toHaveValue('8123');
    expect(screen.getByLabelText('Host')).toBeInTheDocument();
    expect(screen.getByLabelText('Usar HTTPS')).not.toBeChecked();
    // …and the sqlsrv TLS switches never leak into it.
    expect(screen.queryByLabelText('Criptografar conexão')).not.toBeInTheDocument();

    // Leaving the engine hides it again.
    await user.click(screen.getByRole('radio', { name: 'MySQL' }));
    expect(screen.queryByLabelText('Usar HTTPS')).not.toBeInTheDocument();
    expect(screen.getByLabelText('Porta')).toHaveValue('3306');
  });

  it('moves the default port to 8443 when HTTPS is switched on', async () => {
    const user = userEvent.setup();
    renderWithProviders(<ConnectionForm />);

    await user.click(screen.getByRole('radio', { name: 'ClickHouse' }));
    await user.click(screen.getByLabelText('Usar HTTPS'));

    // The whole effect of `secure` on the connection is the scheme and the
    // port that goes with it.
    expect(screen.getByLabelText('Porta')).toHaveValue('8443');

    await user.click(screen.getByLabelText('Usar HTTPS'));
    expect(screen.getByLabelText('Porta')).toHaveValue('8123');
  });

  it('never clobbers a port the user typed', async () => {
    const user = userEvent.setup();
    renderWithProviders(<ConnectionForm />);

    await user.click(screen.getByRole('radio', { name: 'ClickHouse' }));
    await user.clear(screen.getByLabelText('Porta'));
    await user.type(screen.getByLabelText('Porta'), '9440');
    await user.click(screen.getByLabelText('Usar HTTPS'));

    expect(screen.getByLabelText('Porta')).toHaveValue('9440');
  });

  it('sends the HTTPS switch inside the options json', async () => {
    const user = userEvent.setup();
    let body: Record<string, unknown> | null = null;

    server.use(
      http.post('*/api/v1/datasources', async ({ request }) => {
        body = (await request.json()) as Record<string, unknown>;
        return HttpResponse.json(
          { data: makeDatasource({ engine: 'clickhouse' }) },
          { status: 201 },
        );
      }),
    );

    renderWithProviders(<ConnectionForm />);

    await user.click(screen.getByRole('radio', { name: 'ClickHouse' }));
    await user.type(screen.getByLabelText('Nome'), 'Eventos');
    await user.type(screen.getByLabelText('Host'), 'ch.acme.com');
    await user.type(screen.getByLabelText('Banco de dados'), 'analytics');
    await user.type(screen.getByLabelText('Usuário'), 'reader');
    await user.click(screen.getByLabelText('Usar HTTPS'));
    await user.click(screen.getByRole('button', { name: /Criar/ }));

    await waitFor(() => expect(body).not.toBeNull());
    expect(body).toMatchObject({
      engine: 'clickhouse',
      port: 8443,
      database: 'analytics',
      options: { secure: true },
    });
    // sqlsrv's keys must not ride along on another engine's options.
    expect(body).not.toHaveProperty('options.encrypt');
  });

  it('edit: seeds the switch from the stored options', () => {
    renderWithProviders(
      <ConnectionForm
        dataSource={makeDatasource({
          engine: 'clickhouse',
          port: 8443,
          options: { secure: true },
        })}
      />,
    );

    expect(screen.getByLabelText('Usar HTTPS')).toBeChecked();
    expect(screen.getByLabelText('Porta')).toHaveValue('8443');
  });
});
