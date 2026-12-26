import { screen } from '@testing-library/react';
import { beforeAll, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { renderWithProviders } from '../__tests__/test-utils';
import { dashboardsApi } from '../api';
import { PointXray } from './PointXray';

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

it('names the point and the rest in the language of the reader', async () => {
  vi.spyOn(dashboardsApi, 'render').mockResolvedValue({
    block: {
      type: 'kpis',
      items: [
        { label: 'This point', value: '10' },
        { label: 'The rest', value: '20' },
      ],
    },
    meta: { rowCount: 2 },
  } as never);
  renderWithProviders(
    <PointXray
      name="Receita"
      point={{ at: { '@0': 'BR' }, label: 'BR' }}
      groups={[{ field: 'status', label: 'Situação' }]}
      asked={{ widget: 'w1', params: {}, paramsKey: '', mode: undefined, filters: {} } as never}
      onClose={() => {}}
    />,
  );
  expect(await screen.findByText('Este ponto')).toBeInTheDocument();
  expect(screen.getByText('O restante')).toBeInTheDocument();
});
