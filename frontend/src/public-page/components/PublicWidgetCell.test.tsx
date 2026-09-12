import { act, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it } from 'vitest';
import { I18nextProvider } from 'react-i18next';
import { setBlockLocale } from '@/shared/blocks/format';
import type { Block } from '@/shared/blocks/types';
import { publicI18n } from '../i18n';
import { usePublicStore, bindApi } from '../store';
import { PublicWidgetCell } from './PublicWidgetCell';

const item = { widget: 'w1', x: 0, y: 0, w: 12, h: 4 };
const blocks: Block[] = [
  {
    type: 'table',
    columns: [{ key: 'country', label: 'Country' }],
    rows: [{ country: 'BR' }],
    k: [{ country: 'BR' }],
  },
  {
    type: 'pivot',
    rowFields: ['Country'],
    colFields: [],
    rowHeaders: [['BR']],
    colHeaders: [[]],
    measures: [{ key: 'revenue', label: 'Revenue' }],
    cells: [[10]],
    kRowKeys: ['country'],
  },
];
afterEach(() => {
  bindApi(null);
  setBlockLocale('pt-BR');
});
it.each(blocks)('offers keyboard actions only for a permitted target in a $type', async (block) => {
  await publicI18n.changeLanguage('en');
  setBlockLocale('en');
  bindApi(null);
  const user = userEvent.setup();
  const drill = { mode: 'filter', emit: [{ as: 'country' }], autoBind: true };
  const dashboard = {
    name: 'Sales',
    version: 1,
    layout: [item],
    widgets: [],
    filters: [{ key: 'other', label: 'Other', type: 'text' as const }],
  };
  usePublicStore.setState({
    dashboard,
    filterValues: {},
    cells: { w1: { status: 'ready', name: 'Sales', paramsKey: '', block, meta: { drill } } },
  });
  render(
    <I18nextProvider i18n={publicI18n}>
      <PublicWidgetCell item={item} />
    </I18nextProvider>,
  );
  expect(screen.queryByRole('button', { name: /^Explore data:/ })).not.toBeInTheDocument();
  act(() =>
    usePublicStore.setState({
      dashboard: { ...dashboard, filters: [{ key: 'country', label: 'Country', type: 'text' }] },
    }),
  );
  const action = screen.getByRole('button', { name: /^Explore data:/ });
  action.focus();
  await user.keyboard('{Enter}');
  expect(usePublicStore.getState().filterValues.country).toBe('BR');
  act(() =>
    usePublicStore.setState({
      cells: {
        w1: {
          ...usePublicStore.getState().cells.w1,
          meta: { drill: { ...drill, mode: 'url', urlTemplate: 'https://example.test' } },
        },
      },
    }),
  );
  expect(screen.queryByRole('button', { name: /^Explore data:/ })).not.toBeInTheDocument();
});
