import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, beforeEach, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { renderWithProviders } from '@/features/dashboards/__tests__/test-utils';
import { useBuilderStore } from '../../builder-store';
import type { ResultColumn } from '../../types';
import { PreferencesPanel } from './PreferencesPanel';

const columns: ResultColumn[] = [
  { name: 'photo', type: 'string', label: 'Foto' },
  { name: 'total', type: 'number', label: 'Total' },
];
const style = () => useBuilderStore.getState().draft.display.style;

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
beforeEach(() => {
  useBuilderStore.getState().init({ kind: 'sql', dataSourceUlid: 'source' });
  useBuilderStore.getState().setDisplayType('table');
  renderWithProviders(<PreferencesPanel columns={columns} preview={null} />);
});

it('writes how the table is laid out, and nothing when it is as it came', async () => {
  const user = userEvent.setup();
  await user.click(screen.getByText('Linhas e colunas'));
  await user.selectOptions(screen.getByLabelText('Colunas congeladas'), '2 colunas');
  await user.click(screen.getByLabelText('Linhas alternadas'));
  const widths = screen.getByRole('group', { name: 'Largura das colunas' });
  await user.type(widths.querySelector('input')!, '20');
  await user.tab();
  // The narrowest there is.
  expect(style().grid).toEqual({ freeze: 2, stripes: true, widths: { photo: 48 } });

  await user.selectOptions(screen.getByLabelText('Colunas congeladas'), '1 coluna');
  await user.click(screen.getByLabelText('Linhas alternadas'));
  await user.clear(widths.querySelector('input')!);
  expect(style().grid).toBeUndefined();
});

it('shows a text as a picture', async () => {
  const user = userEvent.setup();
  await user.click(screen.getByText('Formato de cada coluna'));
  await user.selectOptions(screen.getByRole('combobox', { name: 'Foto' }), 'Imagem');
  expect(style().formats).toEqual({ photo: { kind: 'image' } });
  expect(screen.getByText(/endereço https da imagem/)).toBeVisible();
  expect(screen.queryByRole('switch', { name: 'Compactar valores' })).toBeNull();
});
