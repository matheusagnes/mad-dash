import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { renderWithProviders } from '@/features/organization/__tests__/test-utils';
import { joined, pasted, textsOf } from '../texts';
import { TranslationsPanel } from '../TranslationsPanel';

const BASE = '*/api/v1/organizations/current/translations';
const server = setupTestServer(
  http.get(BASE, () => HttpResponse.json({ data: [{ locale: 'es', texts: 1 }] })),
  http.get(`${BASE}/es`, () => HttpResponse.json({ data: [{ source: 'Vendas', text: 'Ventas' }] })),
  http.get('*/api/v1/dashboards', () => HttpResponse.json({ data: [], meta: {} })),
);
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

it('writes a language with what is there and what comes from a spreadsheet', async () => {
  const user = userEvent.setup();
  let saved: unknown;
  server.use(
    http.put(`${BASE}/es`, async ({ request }) => {
      saved = await request.json();
      return HttpResponse.json({ data: (saved as { texts: unknown }).texts });
    }),
  );
  renderWithProviders(<TranslationsPanel />);
  await user.click(await screen.findByRole('button', { name: /espanhol/i }));
  expect(await screen.findByLabelText('Tradução de Vendas')).toHaveValue('Ventas');

  await user.type(screen.getByLabelText(/^Texto como está/), 'Sem tradução');
  await user.click(screen.getAllByRole('button', { name: 'Adicionar' })[0]!);
  expect(screen.getByText(/1 texto sem tradução/)).toBeInTheDocument();
  await user.click(screen.getByText('Colar de uma planilha'));
  await user.click(screen.getByLabelText(/^Duas colunas/));
  await user.paste('tinta\tink\nVendas\t');
  await user.click(screen.getAllByRole('button', { name: 'Adicionar' })[1]!);
  await user.click(screen.getByRole('button', { name: 'Salvar' }));
  await waitFor(() =>
    expect(saved).toEqual({
      texts: [
        { source: 'Vendas', text: 'Ventas' },
        { source: 'tinta', text: 'ink' },
      ],
    }),
  );
});

it('opens only what is a language, and says when it cannot read', async () => {
  const user = userEvent.setup();
  server.use(http.get(`${BASE}/fr`, () => new HttpResponse(null, { status: 500 })));
  renderWithProviders(<TranslationsPanel />);
  const code = await screen.findByLabelText('Código do idioma');
  await user.type(code, 'Fr_FR');
  expect(screen.getByRole('button', { name: 'Abrir idioma' })).toBeDisabled();
  await user.clear(code);
  await user.type(code, 'fr{Enter}');
  expect(await screen.findByRole('alert', {}, { timeout: 5000 })).toHaveTextContent(
    'Não foi possível ler as traduções.',
  );
}, 10_000);

it('finds each text of a dashboard once', () => {
  const dashboard = {
    name: 'Vendas',
    filters: [
      {
        key: 'uf',
        label: 'Estado',
        type: 'select' as const,
        options: [{ value: 'SP', label: 'São Paulo' }],
      },
    ],
    layout: {
      tabs: [{ id: 'a', title: 'Geral' }],
      items: [
        {
          kind: 'text' as const,
          id: 't',
          variant: 'callout' as const,
          title: 'Atenção',
          text: 'Até ontem',
          x: 0,
          y: 0,
          w: 1,
          h: 1,
        },
        {
          kind: 'text' as const,
          id: 'u',
          variant: 'text' as const,
          text: 'a'.repeat(2001),
          x: 0,
          y: 0,
          w: 1,
          h: 1,
        },
      ],
    },
  };
  expect(textsOf(dashboard, [{ name: 'Vendas' }, { name: 'Por mês' }])).toEqual([
    'Vendas',
    'Geral',
    'Estado',
    'São Paulo',
    'Por mês',
    'Atenção',
    'Até ontem',
  ]);
  expect(joined([{ source: 'a', text: 'b' }], pasted('a\t\r\nc\td\n\n'))).toEqual([
    { source: 'a', text: 'b' },
    { source: 'c', text: 'd' },
  ]);
});
