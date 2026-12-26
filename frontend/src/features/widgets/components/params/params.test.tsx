import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, beforeEach, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import { renderWithProviders } from '@/features/dashboards/__tests__/test-utils';
import { useBuilderStore } from '../../builder-store';
import { paramDiff } from '../../lib/sql-params';
import type { WidgetParam } from '../../types';
import { WidgetParamsSection } from './WidgetParamsSection';

const params = () => useBuilderStore.getState().draft.params;

function open(sql: string, declared: WidgetParam[]) {
  const store = useBuilderStore.getState();
  store.setSqlText(sql);
  store.setParams(declared);
  renderWithProviders(<WidgetParamsSection engine="pgsql" serverError={null} />);
  return userEvent.setup();
}

beforeAll(() => i18n.changeLanguage('pt-BR'));
beforeEach(() => useBuilderStore.getState().init({ kind: 'sql', dataSourceUlid: 'source' }));

describe('the parameters of a SQL analysis', () => {
  it('makes a condition on a column, with the ways to compare of its type', async () => {
    const user = open('select 1 where :total', [{ name: 'total', type: 'number' }]);
    expect(screen.queryByRole('combobox', { name: 'Como total compara' })).toBeNull();
    await user.type(screen.getByLabelText('Compara a coluna (opcional)'), 'o.total');
    expect(params()[0]).toMatchObject({ column: 'o.total' });
    expect(screen.getByText('WHERE :total')).toBeInTheDocument();

    await user.click(screen.getByRole('combobox', { name: 'Como total compara' }));
    expect(screen.queryByRole('option', { name: 'contém' })).toBeNull();
    await user.click(screen.getByRole('option', { name: 'é a partir de' }));
    expect(params()[0]).toMatchObject({ op: '>=' });
    // Only one of several values can be a list.
    expect(screen.queryByRole('switch', { name: 'Aceita vários valores' })).toBeNull();

    await user.clear(screen.getByLabelText('Compara a coluna (opcional)'));
    expect(params()[0].column).toBeUndefined();
    expect(params()[0].op).toBeUndefined();
  });

  it('takes several values, one in each line, with their commas', async () => {
    const user = open('select 1 where a in (:x)', [{ name: 'x', type: 'string', default: 'z' }]);
    await user.click(screen.getByRole('switch', { name: 'Aceita vários valores' }));
    expect(params()[0]).toMatchObject({ multiple: true, default: null });
    await user.type(screen.getByLabelText('Valores padrão, um por linha'), 'a, b{Enter}c');
    expect(params()[0].default).toEqual(['a, b', 'c']);
    expect(screen.getByText('IN (:x)')).toBeInTheDocument();
  });

  it('gives a selection its options', async () => {
    const user = open('select 1 where a = :x', [{ name: 'x', type: 'string', kind: 'select' }]);
    await user.type(screen.getByLabelText('Opções, uma por linha'), 'SP{Enter}RJ');
    await waitFor(() => expect(params()[0].options).toEqual(['SP', 'RJ']));
  });

  it('uses one name for a period with a column, and two without it', () => {
    const period = { name: 'when', type: 'date_range' } as const;
    expect(paramDiff(['when'], [{ ...period, column: 'at' }])).toEqual({
      undeclared: [],
      missing: [],
    });
    expect(paramDiff(['when'], [period])).toEqual({ undeclared: ['when'], missing: ['when'] });
  });
});
