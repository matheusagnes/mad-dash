import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { renderWithProviders } from '@/features/settings/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import { LiveCardDialog } from './LiveCardDialog';

const server = setupTestServer();
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

const asked: string[] = [];

function serve() {
  asked.length = 0;
  server.use(
    http.get('*/api/v1/live', ({ request }) => {
      const url = new URL(request.url);
      asked.push(url.searchParams.get('quotes') ?? url.searchParams.get('city') ?? '');
      return HttpResponse.json({
        data: {
          block: { type: 'kpis', items: [{ label: 'x', value: '1' }] },
          source: { name: 'Somebody', url: 'https://example.com', license: 'ODbL' },
          checkedAt: null,
        },
      });
    }),
    http.get('*/api/public/v1/places/RS', () =>
      HttpResponse.json({
        view: '0 0 1 1',
        places: [
          ['4305108', 'Caxias do Sul', ''],
          ['4314902', 'Porto Alegre', ''],
        ],
      }),
    ),
  );
}

it('saves the quotes that were chosen, after showing them', async () => {
  serve();
  const user = userEvent.setup();
  const onSave = vi.fn();
  renderWithProviders(<LiveCardDialog onSave={onSave} onClose={() => {}} />);
  await user.click(screen.getByRole('checkbox', { name: 'Euro' }));
  await user.click(screen.getByRole('checkbox', { name: 'CDI' }));
  await waitFor(() => expect(asked.at(-1)).toBe('usd,cdi'));
  await user.click(screen.getByRole('button', { name: 'Salvar' }));
  expect(onSave).toHaveBeenCalledWith({ title: '', live: { quotes: ['usd', 'cdi'] } });
});

it('finds a city without its accents, and changes only the city', async () => {
  serve();
  const user = userEvent.setup();
  const onSave = vi.fn();
  const item = {
    kind: 'text' as const,
    id: 'a',
    text: '',
    variant: 'live' as const,
    title: 'Aqui',
    live: { city: '4314902' },
    x: 0,
    y: 0,
    w: 4,
    h: 3,
  };
  renderWithProviders(<LiveCardDialog item={item} onSave={onSave} onClose={() => {}} />);
  expect(await screen.findByText('Cidade: Porto Alegre')).toBeInTheDocument();
  await user.type(screen.getByRole('combobox', { name: 'Cidade' }), 'CÁXIAS');
  await user.click(screen.getByRole('option', { name: 'Caxias do Sul' }));
  await waitFor(() => expect(asked.at(-1)).toBe('4305108'));
  await user.click(screen.getByRole('button', { name: 'Salvar' }));
  expect(onSave).toHaveBeenCalledWith({ title: 'Aqui', live: { city: '4305108' } });
});
