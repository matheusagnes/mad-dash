import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { GlossaryPage } from '../GlossaryPage';

const role = vi.hoisted(() => ({ role: 'editor' }));
vi.mock('@/features/organizations/queries', () => ({ useCurrentRole: () => role }));

const server = setupTestServer();
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

const active = { ulid: 't1', name: 'Cliente ativo', definition: 'Comprou em 90 dias.' };

function open(as: string, terms: unknown[]) {
  role.role = as;
  server.use(http.get('*/api/v1/glossary', () => HttpResponse.json({ data: terms })));
  render(
    <QueryClientProvider client={new QueryClient()}>
      <GlossaryPage />
    </QueryClientProvider>,
  );
}

it('lets an editor write a term, and says when the name is taken', async () => {
  const sent: unknown[] = [];
  open('editor', []);
  server.use(
    http.post('*/api/v1/glossary', async ({ request }) => {
      sent.push(await request.json());
      const error = { code: 'validation.failed', message: 'x', details: { name: ['unique'] } };
      return HttpResponse.json({ error }, { status: 422 });
    }),
  );
  const user = userEvent.setup();
  await user.click(await screen.findByRole('button', { name: 'Novo termo' }));
  await user.type(screen.getByLabelText('Termo'), ' Cliente ativo ');
  expect(screen.getByRole('button', { name: 'Salvar' })).toBeDisabled();
  await user.type(screen.getByLabelText('O que significa'), 'Comprou.');
  await user.click(screen.getByRole('button', { name: 'Salvar' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('Já existe um termo com este nome.');
  expect(sent).toEqual([{ name: 'Cliente ativo', definition: 'Comprou.' }]);
});

it('lets a reader search and read, and not write', async () => {
  open('viewer', [active, { ulid: 't2', name: 'Receita', definition: 'Sem impostos.' }]);
  await userEvent.setup().type(await screen.findByLabelText('Buscar no glossário'), '90 dias');
  expect(screen.getByText('Cliente ativo')).toBeInTheDocument();
  expect(screen.queryByText('Receita')).not.toBeInTheDocument();
  expect(screen.queryByRole('button')).not.toBeInTheDocument();
});
