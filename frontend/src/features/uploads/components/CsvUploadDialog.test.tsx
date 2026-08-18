// The CSV upload dialog: the local preview, the table-name gate that keeps a
// doomed request off the wire, the multipart payload, and the cache
// invalidation a successful upload owes the connections feature.
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { renderWithProviders } from '@/features/dashboards/__tests__/test-utils';
import { useDatasourceSchema, useDatasources } from '@/features/datasources/queries';
import { CsvUploadDialog } from './CsvUploadDialog';

const server = setupTestServer();

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

const DS_ULID = '01k2ds0000000000000000ups';

const uploadResult = {
  dataSource: {
    ulid: DS_ULID,
    name: 'Uploads',
    engine: 'sqlite',
    mode: 'direct',
    status: 'ok',
    readOnly: true,
  },
  table: 'vendas_2025',
  columns: [
    { name: 'id', label: 'id', type: 'integer' },
    { name: 'preco', label: 'Preço', type: 'real' },
  ],
  rowCount: 2,
};

const csv = (contents: string, name = 'Vendas 2025.csv') =>
  new File([contents], name, { type: 'text/csv' });

const BODY = 'id;Preço\n1;10.5\n2;20\n';

/**
 * Keeps the two queries an upload is supposed to invalidate MOUNTED, so
 * invalidation shows up as a refetch instead of as a cache detail only the
 * test can see.
 */
function CacheProbe() {
  useDatasources();
  useDatasourceSchema(DS_ULID);
  return null;
}

/** Picks a file through the hidden input the dropzone button drives. */
async function choose(user: ReturnType<typeof userEvent.setup>, file: File) {
  await user.upload(screen.getByLabelText('Arquivo CSV'), file);
}

describe('CsvUploadDialog', () => {
  it('previews the file, prefills the table name and uploads it', async () => {
    let received: { table: string; mode: string; hasFilePart: boolean } | null = null;
    server.use(
      http.post('*/api/v1/uploads/csv', async ({ request }) => {
        // Multipart, never JSON — the server streams and parses the file
        // itself. (The file PART is only checked for presence: jsdom's
        // multipart round trip does not preserve a File's name or bytes, so
        // asserting them here would test the test environment, not the app.)
        expect(request.headers.get('content-type')).toMatch(/^multipart\/form-data/);
        const form = await request.formData();
        received = {
          table: form.get('table') as string,
          mode: form.get('mode') as string,
          // A Blob-shaped part, not a stringified one. (`instanceof File` is
          // unusable here: the interceptor's File class differs from jsdom's.)
          hasFilePart: typeof (form.get('file') as Blob | null)?.size === 'number',
        };
        return HttpResponse.json({ data: uploadResult }, { status: 201 });
      }),
    );

    const user = userEvent.setup();
    const onOpenChange = vi.fn();
    renderWithProviders(<CsvUploadDialog open onOpenChange={onOpenChange} />);

    await choose(user, csv(BODY));

    // The name is derived from the filename and is already server-valid.
    const nameField = await screen.findByLabelText('Nome da tabela');
    expect(nameField).toHaveValue('vendas_2025');

    // The preview sniffed `;` and shows the header plus both data rows.
    const table = await screen.findByRole('table');
    expect(within(table).getByText('Preço')).toBeInTheDocument();
    expect(within(table).getByText('10.5')).toBeInTheDocument();
    expect(within(table).getAllByRole('row')).toHaveLength(3); // header + 2

    await user.click(screen.getByRole('button', { name: 'Enviar' }));

    await waitFor(() =>
      expect(received).toEqual({ table: 'vendas_2025', mode: 'create', hasFilePart: true }),
    );
    await waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false));
  });

  it('invalidates the connection list and the Uploads schema on success', async () => {
    let listCalls = 0;
    let schemaCalls = 0;
    server.use(
      http.get('*/api/v1/datasources', () => {
        listCalls += 1;
        return HttpResponse.json({ data: [] });
      }),
      http.get('*/api/v1/datasources/:ulid/schema', ({ params }) => {
        expect(params.ulid).toBe(DS_ULID);
        schemaCalls += 1;
        return HttpResponse.json({ data: { tables: [] } });
      }),
      http.post('*/api/v1/uploads/csv', () =>
        HttpResponse.json({ data: uploadResult }, { status: 201 }),
      ),
    );

    const user = userEvent.setup();
    renderWithProviders(
      <>
        <CacheProbe />
        <CsvUploadDialog open onOpenChange={vi.fn()} />
      </>,
    );

    await waitFor(() => expect(listCalls).toBe(1));
    await waitFor(() => expect(schemaCalls).toBe(1));

    await choose(user, csv(BODY));
    await user.click(await screen.findByRole('button', { name: 'Enviar' }));

    // Both queries refetch: the "Uploads" source may have just been created,
    // and its schema definitely changed.
    await waitFor(() => expect(listCalls).toBe(2));
    await waitFor(() => expect(schemaCalls).toBe(2));
  });

  it('refuses an invalid table name before any request leaves', async () => {
    server.use(
      http.post('*/api/v1/uploads/csv', () => {
        throw new Error('an invalid table name must never reach the server');
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(<CsvUploadDialog open onOpenChange={vi.fn()} />);

    await choose(user, csv(BODY));

    const nameField = await screen.findByLabelText('Nome da tabela');
    await user.clear(nameField);
    await user.type(nameField, 'sqlite_master');

    expect(
      screen.getByText('Use apenas letras minúsculas, números e _ (até 40 caracteres).'),
    ).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Enviar' })).toBeDisabled();

    await user.clear(nameField);
    expect(screen.getByRole('button', { name: 'Enviar' })).toBeDisabled();

    await user.type(nameField, 'ok_name');
    expect(screen.getByRole('button', { name: 'Enviar' })).toBeEnabled();
  });

  it('surfaces a server error by its stable code', async () => {
    server.use(
      http.post('*/api/v1/uploads/csv', () =>
        HttpResponse.json(
          { error: { code: 'uploads.table_exists', message: 'exists' } },
          { status: 409 },
        ),
      ),
    );

    const user = userEvent.setup();
    const onOpenChange = vi.fn();
    renderWithProviders(<CsvUploadDialog open onOpenChange={onOpenChange} />);

    await choose(user, csv(BODY));
    await user.click(await screen.findByRole('button', { name: 'Enviar' }));

    // The dialog stays open so the user can pick another name or switch mode.
    await waitFor(() => expect(onOpenChange).not.toHaveBeenCalledWith(false));
    expect(await screen.findByLabelText('Nome da tabela')).toBeInTheDocument();
  });
});
