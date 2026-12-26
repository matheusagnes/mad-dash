import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { beforeAll, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { renderWithProviders } from '@/features/settings/__tests__/test-utils';
import { setupTestServer } from '@/test/msw';
import { ReferralsPanel } from '../ReferralsPanel';

const server = setupTestServer();
beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

it('makes the link when asked, and says who came without a name', async () => {
  const url = 'https://bi.example/register?ref=abc';
  server.use(
    http.get('*/api/v1/referrals', () => HttpResponse.json({ data: { url: null, brought: [] } })),
    http.post('*/api/v1/referrals', () =>
      HttpResponse.json({
        data: {
          url,
          brought: [
            { createdAt: '2026-12-20T12:00:00Z', active: true },
            { createdAt: '2026-12-02T12:00:00Z', active: false },
          ],
        },
      }),
    ),
  );
  renderWithProviders(<ReferralsPanel />);
  await userEvent.click(await screen.findByRole('button', { name: 'Criar meu link' }));
  expect(await screen.findByLabelText('Seu link')).toHaveValue(url);
  expect(screen.getByText('2 organizações entraram pelo link')).toBeInTheDocument();
  expect(screen.getAllByText('Não existe mais')).toHaveLength(1);
});
