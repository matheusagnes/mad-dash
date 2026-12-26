/**
 * Settings › Modelos como código.
 *
 * What this panel has to get right, and what is therefore asserted:
 *  - the dry run happens BEFORE anything is applied, and the diff it shows
 *    names the fields and metrics that moved;
 *  - a conflicting file blocks the apply entirely — an archive is a coherent
 *    description of a semantic layer, and half of it is a state nobody asked
 *    for;
 *  - `--prune` travels with the upload only when the box is ticked;
 *  - the roles hold: an editor sees the export and is told applying is
 *    admin-only, a viewer sees nothing at all.
 */
import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { ModelsAsCodePanel } from '../components/ModelsAsCodePanel';
import type { ModelPlan } from '../types';
import { makeMembership, makeOrganization, renderWithProviders } from './test-utils';

const server = setupTestServer();

const ME = '*/api/v1/auth/me';
const ORGANIZATION = '*/api/v1/organizations/current';
const PLAN = '*/api/v1/semantic-code/plan';
const IMPORT = '*/api/v1/semantic-code/import';
const ARCHIVE = '*/api/v1/semantic-code/archive';

function plan(overrides: Partial<ModelPlan> = {}): ModelPlan {
  return {
    prune: false,
    counts: { created: 1, updated: 1, unchanged: 4, conflict: 0, removed: 0, unmanaged: 0 },
    conflicts: 0,
    entries: [
      {
        status: 'created',
        model: 'assinaturas',
        name: 'Assinaturas',
        file: 'models/assinaturas.yaml',
      },
      {
        status: 'updated',
        model: 'vendas',
        name: 'Vendas',
        file: 'models/vendas.yaml',
        changes: [{ section: 'fields', added: ['margem'], changed: ['total'] }],
      },
    ],
    warnings: [],
    ...overrides,
  };
}

function base(role: 'admin' | 'editor' | 'viewer' = 'admin') {
  server.use(
    http.get(ME, () => HttpResponse.json({ data: makeMembership(role) })),
    http.get(ORGANIZATION, () => HttpResponse.json({ data: makeOrganization() })),
  );
}

const archive = (name = 'mad-dash-models-acme-bi.zip') =>
  new File(['PKfake'], name, { type: 'application/zip' });

/**
 * Picks a file through the hidden input the dropzone button drives. `find`,
 * not `get`: the whole import block only exists once the membership query has
 * answered that the caller is an admin.
 */
async function choose(user: ReturnType<typeof userEvent.setup>, file: File) {
  await user.upload(await screen.findByLabelText('Escolher arquivo'), file);
}

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

describe('ModelsAsCodePanel', () => {
  it('reviews the archive before applying it and names what changed', async () => {
    base('admin');
    let planned = 0;
    let applied: { prune: string | null } | null = null;

    server.use(
      http.post(PLAN, async ({ request }) => {
        planned++;
        expect(request.headers.get('content-type')).toMatch(/^multipart\/form-data/);
        const form = await request.formData();
        expect(form.get('file')).not.toBeNull();
        expect(form.get('prune')).toBeNull();

        return HttpResponse.json({ data: plan() });
      }),
      http.post(IMPORT, async ({ request }) => {
        const form = await request.formData();
        applied = { prune: form.get('prune') as string | null };

        return HttpResponse.json({
          data: { ...plan(), applied: true },
        });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(<ModelsAsCodePanel />);

    // Nothing to apply until a file has been reviewed.
    expect(screen.queryByRole('button', { name: 'Aplicar' })).not.toBeInTheDocument();

    await choose(user, archive());
    await user.click(await screen.findByRole('button', { name: 'Revisar mudanças' }));

    // The diff names the model AND the fields that moved.
    expect(await screen.findByText('vendas')).toBeInTheDocument();
    expect(screen.getByText('campos (+margem ~total)')).toBeInTheDocument();
    expect(screen.getByText('assinaturas')).toBeInTheDocument();
    expect(planned).toBe(1);

    await user.click(screen.getByRole('button', { name: 'Aplicar' }));

    await waitFor(() => expect(applied).not.toBeNull());
    expect(applied!.prune).toBeNull();

    // A finished import clears the form: the file has been consumed.
    await waitFor(() =>
      expect(screen.queryByRole('button', { name: 'Aplicar' })).not.toBeInTheDocument(),
    );
  });

  it('refuses to apply a plan that holds a conflict', async () => {
    base('admin');
    const conflicting = plan({
      counts: { created: 0, updated: 1, unchanged: 0, conflict: 1, removed: 0, unmanaged: 0 },
      conflicts: 1,
      entries: [
        {
          status: 'conflict',
          model: 'vendas',
          name: 'Vendas',
          file: 'models/vendas.yaml',
          error: {
            code: 'dataset.invalid_expression',
            message: "Field 'margem': unexpected token at line 1, col 9.",
          },
        },
      ],
    });

    server.use(
      http.post(PLAN, () => HttpResponse.json({ data: conflicting })),
      http.post(IMPORT, () => {
        throw new Error('the apply must never be reachable with a conflict on screen');
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(<ModelsAsCodePanel />);

    await choose(user, archive());
    await user.click(await screen.findByRole('button', { name: 'Revisar mudanças' }));

    expect(await screen.findByText('vendas')).toBeInTheDocument();
    // The conflict keeps the error vocabulary the model builder uses.
    expect(screen.getByText(/^Esta expressão não é válida/)).toHaveTextContent('margem');
    expect(screen.getByRole('button', { name: 'Aplicar' })).toBeDisabled();
  });

  it('sends prune only when the box is ticked', async () => {
    base('admin');
    let prune: string | null = null;

    server.use(
      http.post(PLAN, async ({ request }) => {
        prune = (await request.formData()).get('prune') as string | null;

        return HttpResponse.json({
          data: plan({
            prune: true,
            counts: { created: 0, updated: 0, unchanged: 3, conflict: 0, removed: 2, unmanaged: 0 },
            entries: [
              { status: 'removed', model: 'antigo', name: 'Antigo' },
              { status: 'removed', model: 'legado', name: 'Legado' },
            ],
          }),
        });
      }),
    );

    const user = userEvent.setup();
    renderWithProviders(<ModelsAsCodePanel />);

    await choose(user, archive());
    await user.click(screen.getByRole('checkbox'));
    await user.click(await screen.findByRole('button', { name: 'Revisar mudanças' }));

    await waitFor(() => expect(prune).toBe('1'));
    expect(await screen.findByText('antigo')).toBeInTheDocument();
  });

  it('downloads the archive under the organization slug', async () => {
    base('admin');
    server.use(
      http.get(ARCHIVE, () =>
        HttpResponse.arrayBuffer(new TextEncoder().encode('PK zip bytes').buffer as ArrayBuffer, {
          headers: { 'Content-Type': 'application/zip' },
        }),
      ),
    );

    // Only the two object-URL helpers are replaced: msw's fetch shim builds a
    // `new URL(...)` for every request, so stubbing the whole global would
    // break the download it is meant to observe.
    const createObjectURL = vi.fn(() => 'blob:models');
    const realCreate = URL.createObjectURL;
    const realRevoke = URL.revokeObjectURL;
    URL.createObjectURL = createObjectURL as unknown as typeof URL.createObjectURL;
    URL.revokeObjectURL = vi.fn();

    let downloaded: string | null = null;
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function saved(
      this: HTMLAnchorElement,
    ) {
      downloaded = this.download;
    });

    try {
      const user = userEvent.setup();
      renderWithProviders(<ModelsAsCodePanel />);

      await user.click(await screen.findByRole('button', { name: 'Baixar modelos (.zip)' }));

      await waitFor(() => expect(downloaded).toBe('mad-dash-models-acme-bi.zip'));
      expect(createObjectURL).toHaveBeenCalled();
    } finally {
      click.mockRestore();
      URL.createObjectURL = realCreate;
      URL.revokeObjectURL = realRevoke;
    }
  });

  it('lets an editor export but tells them applying is admin-only', async () => {
    base('editor');

    renderWithProviders(<ModelsAsCodePanel />);

    expect(
      await screen.findByRole('button', { name: 'Baixar modelos (.zip)' }),
    ).toBeInTheDocument();
    expect(screen.getByText(/Só administradores podem aplicar uma importação/)).toBeInTheDocument();
    expect(screen.queryByLabelText('Escolher arquivo')).not.toBeInTheDocument();
  });

  it('renders nothing for a viewer', async () => {
    base('viewer');

    const { container } = renderWithProviders(<ModelsAsCodePanel />);

    await waitFor(() => expect(container).toBeEmptyDOMElement());
  });
});
