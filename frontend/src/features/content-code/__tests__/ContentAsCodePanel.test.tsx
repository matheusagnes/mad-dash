import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import {
  makeMembership,
  makeOrganization,
  renderWithProviders,
} from '@/features/settings/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import type { ContentPlan, Repository } from '../api';
import { ContentAsCodePanel } from '../ContentAsCodePanel';

const server = setupTestServer();
const path = '*/api/v1/content-code';

const none = { created: 0, updated: 0, unchanged: 0, removed: 0, unmanaged: 0, conflict: 0 };

const plan = (more: Partial<ContentPlan> = {}): ContentPlan => ({
  entries: [
    { kind: 'cards', key: 'revenue', name: 'Receita', status: 'updated', changes: ['spec'] },
    { kind: 'models', key: 'orders', name: 'Pedidos', status: 'unchanged', changes: null },
  ],
  warnings: null,
  counts: { ...none, updated: 1, unchanged: 1 },
  canApply: true,
  published: 0,
  review: 'r1',
  ...more,
});

const repository: Repository = {
  url: 'https://git.example.com/team/content.git',
  branch: 'main',
  folder: 'bi',
  username: '',
  hasToken: true,
  appliedCommit: null,
  appliedAt: null,
};

function open(kept: Repository | null = null) {
  server.use(
    http.get('*/api/v1/auth/me', () => HttpResponse.json({ data: makeMembership('admin') })),
    http.get('*/api/v1/organizations/current', () =>
      HttpResponse.json({ data: makeOrganization() }),
    ),
    http.get(`${path}/repository`, () => HttpResponse.json({ data: kept })),
    http.get('*/api/v1/spaces', () => HttpResponse.json({ data: [] })),
  );
  renderWithProviders(<ContentAsCodePanel />);
  return userEvent.setup();
}

const zip = () => new File(['PK'], 'content.zip', { type: 'application/zip' });

const refusal = (status: number, code: string, details: object) =>
  HttpResponse.json({ error: { code, message: 'No.', details } }, { status });

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

it('shows what changes before it applies, and applies what was shown', async () => {
  const sent: FormData[] = [];
  server.use(
    http.post(`${path}/plan`, async ({ request }) => {
      sent.push(await request.formData());
      return HttpResponse.json({ data: plan() });
    }),
    http.post(`${path}/import`, async ({ request }) => {
      sent.push(await request.formData());
      return HttpResponse.json({ data: plan({ published: 1 }) });
    }),
  );
  const user = open();
  await user.upload(screen.getByLabelText('Escolher um .zip', { selector: 'input' }), zip());
  expect(screen.queryByRole('button', { name: 'Aplicar' })).not.toBeInTheDocument();
  await user.click(screen.getByLabelText(/Mover para a lixeira/));
  await user.click(screen.getByRole('button', { name: 'Ver o que muda' }));

  const read = await screen.findByText('Receita');
  expect(read.closest('li')).toHaveTextContent('Muda cartão Receita');
  expect(read.closest('li')).toHaveTextContent('conteúdo');
  expect(screen.queryByText('Pedidos')).not.toBeInTheDocument();
  await user.click(screen.getByLabelText(/Publicar os dashboards/));
  await user.click(screen.getByRole('button', { name: 'Aplicar' }));
  await waitFor(() => expect(sent).toHaveLength(2));
  expect(sent[0]!.get('prune')).toBe('1');
  expect(Object.fromEntries([...sent[1]!].filter(([name]) => name !== 'file'))).toEqual({
    prune: '1',
    publish: '1',
    review: 'r1',
  });
});

it('asks again for the changes when what is taken away is another choice', async () => {
  server.use(http.post(`${path}/plan`, () => HttpResponse.json({ data: plan() })));
  const user = open();
  await user.upload(screen.getByLabelText('Escolher um .zip', { selector: 'input' }), zip());
  await user.click(screen.getByRole('button', { name: 'Ver o que muda' }));
  await screen.findByRole('button', { name: 'Aplicar' });
  await user.click(screen.getByLabelText(/Mover para a lixeira/));
  await waitFor(() =>
    expect(screen.queryByRole('button', { name: 'Aplicar' })).not.toBeInTheDocument(),
  );
});

it('says what is wrong in a file as text, and applies nothing', async () => {
  const name = '<img src=x onerror=alert(1)>';
  server.use(
    http.post(`${path}/plan`, () =>
      HttpResponse.json({
        data: plan({
          canApply: false,
          counts: { ...none, conflict: 1 },
          entries: [
            {
              kind: 'cards',
              key: 'x',
              name,
              status: 'conflict',
              file: 'cards/x.yaml',
              changes: [],
              error: {
                code: 'validation.failed',
                message: 'There is no model.',
                details: { reason: 'unknown_reference', field: 'model', value: 'sales' },
              },
            },
          ],
        }),
      }),
    ),
  );
  const user = open();
  await user.upload(screen.getByLabelText('Escolher um .zip', { selector: 'input' }), zip());
  await user.click(screen.getByRole('button', { name: 'Ver o que muda' }));
  expect(await screen.findByText(name)).toBeInTheDocument();
  expect(document.querySelector('img')).toBeNull();
  expect(screen.getByText(/não existe aqui nem nos arquivos: model sales/)).toBeInTheDocument();
  expect(screen.getByRole('button', { name: 'Aplicar' })).toBeDisabled();
});

it('connects a repository, and says why it was refused', async () => {
  const sent: unknown[] = [];
  server.use(
    http.put(`${path}/repository`, async ({ request }) => {
      sent.push(await request.json());
      return sent.length === 1
        ? refusal(502, 'repository.unavailable', { reason: 'refused' })
        : HttpResponse.json({ data: repository });
    }),
  );
  const user = open();
  await user.type(await screen.findByLabelText('Endereço do repositório'), repository.url);
  await user.type(screen.getByLabelText('Pasta'), '/bi/');
  await user.type(screen.getByLabelText('Token de acesso'), 'secret');
  await user.click(screen.getByRole('button', { name: 'Conectar' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('O repositório recusou o token.');
  await user.click(screen.getByRole('button', { name: 'Conectar' }));
  expect(await screen.findByText(repository.url)).toBeInTheDocument();
  expect(sent[1]).toEqual({
    url: repository.url,
    branch: 'main',
    folder: 'bi',
    username: '',
    token: 'secret',
  });
});

it('applies the commit that was read, and sends a proposal', async () => {
  const sent: unknown[] = [];
  server.use(
    http.post(`${path}/repository/plan`, () => HttpResponse.json({ data: plan({ commit: 'c1' }) })),
    http.post(`${path}/repository/import`, async ({ request }) => {
      sent.push(await request.json());
      return HttpResponse.json({ data: plan() });
    }),
    http.post(`${path}/repository/propose`, async ({ request }) => {
      sent.push(await request.json());
      return HttpResponse.json(
        { data: { branch: 'mad-dash/today', commit: 'c2', files: 2 } },
        { status: 201 },
      );
    }),
  );
  const user = open(repository);
  await screen.findByText(repository.url);
  await user.click(screen.getByRole('button', { name: 'Ver o que muda' }));
  await user.click(await screen.findByRole('button', { name: 'Aplicar' }));
  await waitFor(() =>
    expect(sent).toEqual([{ prune: false, publish: false, review: 'r1', commit: 'c1' }]),
  );

  const form = screen.getByLabelText('O que mudou').closest('form')!;
  await user.type(within(form).getByLabelText('O que mudou'), 'Novo cartão');
  await user.click(within(form).getByRole('button', { name: 'Enviar proposta' }));
  expect(await screen.findByText('2 arquivos no branch mad-dash/today')).toBeInTheDocument();
  expect(sent[1]).toEqual({ message: 'Novo cartão' });
});
