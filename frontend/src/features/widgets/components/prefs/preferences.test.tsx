import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, beforeEach, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import type { Block } from '@/shared/blocks/types';
import { draftSpec, useBuilderStore } from '../../builder-store';
import type { BlockType, ResultColumn } from '../../types';
import { PivotPreferences } from '../pivot/PivotPreferences';
import { PreferencesPanel } from './PreferencesPanel';

const columns: ResultColumn[] = [
  { name: 'region', type: 'string', label: 'Região' },
  { name: 'total', type: 'number', label: 'Total' },
  { name: 'target', type: 'number', label: 'Alvo' },
];
const style = () => useBuilderStore.getState().draft.display.style;

function open(type: BlockType, preview: Block | null = null) {
  useBuilderStore.getState().setDisplayType(type);
  render(<PreferencesPanel columns={columns} preview={preview} />);
  return userEvent.setup();
}

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
beforeEach(() => {
  useBuilderStore.getState().init({ kind: 'sql', dataSourceUlid: 'source' });
});

describe('preferences that the server draws with', () => {
  it('writes a rule that the server takes', async () => {
    const user = open('table');
    await user.click(screen.getByText('Cores por regra'));
    await user.click(screen.getByRole('button', { name: 'Adicionar cor' }));
    const rule = within(screen.getByRole('group', { name: 'Regra 1' }));
    await user.clear(rule.getByLabelText('Valor'));
    await user.type(rule.getByLabelText('Valor'), '25');
    await user.type(rule.getByLabelText('O que a cor quer dizer'), 'Baixo');
    expect(style().conditions).toEqual([
      { col: 'total', kind: 'rule', op: '<', value: 25, tone: 'neg', label: 'Baixo' },
    ]);

    await user.selectOptions(rule.getByLabelText('Comparar com'), 'Alvo');
    expect(JSON.parse(JSON.stringify(style().conditions))).toEqual([
      { col: 'total', kind: 'rule', op: '<', valueCol: 'target', tone: 'neg', label: 'Baixo' },
    ]);
    await user.selectOptions(rule.getByLabelText('Quando o valor'), 'está entre');
    expect(style().conditions).toMatchObject([{ op: 'between', value: 0, to: 100 }]);
    expect(style().conditions?.[0]).not.toHaveProperty('valueCol');

    await user.selectOptions(rule.getByLabelText('Como colorir'), 'Com uma barra na célula');
    expect(style().conditions).toEqual([{ col: 'total', kind: 'bar' }]);
    await user.click(rule.getByRole('button', { name: 'Remover Regra 1' }));
    expect(style().conditions).toBeUndefined();
  });

  it('puts the first rule first', async () => {
    useBuilderStore.getState().patchStyle({
      conditions: [
        { col: 'total', kind: 'rule', op: '>', value: 1, tone: 'pos' },
        { col: 'target', kind: 'bar' },
      ],
    });
    const user = open('table');
    await user.click(screen.getByRole('button', { name: 'Subir Regra 2' }));
    expect(style().conditions?.map((c) => c.kind)).toEqual(['bar', 'rule']);
  });

  it('takes a goal from another column, and never its name', async () => {
    const user = open('bars');
    await user.click(screen.getByText('Metas'));
    await user.click(screen.getByRole('button', { name: 'Adicionar meta' }));
    expect(style().goals).toEqual([{ value: 100, label: 'Meta' }]);
    await user.selectOptions(screen.getByLabelText('De onde vem a meta'), 'Alvo');
    expect(JSON.parse(JSON.stringify(style().goals))).toEqual([{ col: 'target', label: 'Meta' }]);
  });

  it('forgets of a format what the next kind does not take', async () => {
    useBuilderStore
      .getState()
      .patchStyle({ format: { kind: 'currency', currency: 'USD', prefix: '~' } });
    const user = open('bar');
    await user.selectOptions(screen.getByLabelText('Formato'), 'Duração');
    expect(style().format).toEqual({ kind: 'duration', unit: 'seconds', prefix: '~' });
    await user.selectOptions(screen.getByLabelText('Formato'), 'Data');
    expect(style().format).toEqual({ kind: 'date', date: 'short' });
  });

  it('takes the logarithm away from a stack', async () => {
    useBuilderStore.getState().patchStyle({ axes: { log: true, x: 'Mês' } });
    const user = open('bars');
    await user.click(screen.getByText('Mais opções de visualização'));
    expect(screen.getByLabelText('Escala logarítmica')).toBeChecked();
    await user.click(screen.getByLabelText('Empilhado até 100%'));
    expect(style().percent).toBe(true);
    expect(style().axes?.log).toBeUndefined();
    expect(screen.queryByLabelText('Escala logarítmica')).not.toBeInTheDocument();
  });

  it('orders the steps of a waterfall by the labels on the screen', async () => {
    const step = (label: string) => ({ label, value: 1, from: 0, to: 1, tone: 'pos' as const });
    const user = open('waterfall', {
      type: 'waterfall',
      steps: [step('Vendas'), step('Custos')],
      total: 2,
    } as Block);
    await user.click(screen.getByText('Mais opções de visualização'));
    await user.click(screen.getByText('Ordem dos itens'));
    await user.click(screen.getByRole('button', { name: 'Subir Custos' }));
    expect(style().order).toEqual(['Custos', 'Vendas']);
  });
});

it('a pivot saves its colors', async () => {
  const store = useBuilderStore.getState();
  store.init({
    kind: 'pivot',
    datasetUlid: 'sales',
    spec: {
      pivot: {
        rows: [{ field: 'region' }],
        cols: [],
        values: [{ metric: 'revenue' }],
        options: { rowSubtotals: true, rowTotals: true, colTotals: true, grandTotal: true },
        filters: [],
      },
    },
  });
  render(<PivotPreferences />);
  const user = userEvent.setup();
  await user.click(screen.getByText('Cores por regra'));
  await user.click(screen.getByRole('button', { name: 'Adicionar cor' }));
  const spec = draftSpec(useBuilderStore.getState().draft, 'pivot');
  expect(spec.display?.style?.conditions).toMatchObject([{ col: 'revenue', kind: 'rule' }]);
  store.init({ kind: 'pivot', datasetUlid: 'sales', spec });
  expect(style().conditions).toHaveLength(1);
});
