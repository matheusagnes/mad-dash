import { screen } from '@testing-library/react';
import { HttpResponse, http } from 'msw';
import { Route, Routes } from 'react-router';
import { beforeAll, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { setupTestServer } from '@/test/msw';
import { DictionaryPage } from '../DictionaryPage';
import { renderWithProviders } from './test-utils';

const asked: string[] = [];
setupTestServer(
  http.get('*/api/v1/browse/tables/dictionary', ({ request }) => {
    asked.push(new URL(request.url).search);
    return HttpResponse.json({ error: { code: 'browse.table', message: 'no' } }, { status: 404 });
  }),
);

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

const pages = (
  <Routes>
    <Route path="/dictionary" element={<DictionaryPage />} />
    <Route path="/browse" element={<h1>All the tables</h1>} />
  </Routes>
);

it('goes to the list of tables when the address says none, without asking the server', async () => {
  renderWithProviders(pages, { route: '/dictionary' });
  expect(await screen.findByRole('heading', { name: 'All the tables' })).toBeInTheDocument();
  expect(asked).toEqual([]);
});

it('says which table it could not read', async () => {
  renderWithProviders(pages, { route: '/dictionary?datasource=d1&table=orders' });
  expect(await screen.findByRole('alert')).toBeInTheDocument();
  expect(screen.getByRole('heading', { level: 1, name: 'orders' })).toBeInTheDocument();
});
