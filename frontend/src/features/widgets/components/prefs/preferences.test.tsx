import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import type { Goal } from '@/features/goals/api';
import type { Block } from '@/shared/blocks/types';
import { draftSpec, useBuilderStore } from '../../builder-store';
import type { BlockType, ResultColumn } from '../../types';
import { PivotPreferences } from '../pivot/PivotPreferences';
import { PreferencesPanel } from './PreferencesPanel';

const goals = vi.hoisted((): Goal[] => [
  {
    ulid: 'g1',
    name: 'Meta do time',
    metric: 'revenue',
    metricLabel: 'Revenue',
    field: 'paid_at',
    kind: 'reach',
    by: null,
    dataset: { ulid: 'sales', name: 'Vendas' },
    canEdit: true,
    updatedAt: null,
  },
]);
vi.mock('@/features/goals/api', async (original) => ({
  ...(await original<typeof import('@/features/goals/api')>()),
  useGoals: () => ({ data: goals }),
}));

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

vi.mock('../../queries', () => ({
  useWidgets: ({ search }: { search?: string }) => ({
    data: {
      widgets: [
        { ulid: 'c1', name: 'Vendas do ano' },
        { ulid: 'c2', name: 'Meta do ano' },
      ].filter(({ name }) => name.includes(search ?? '')),
    },
  }),
  useWidget: (ulid?: string) => ({
    data: ulid === 'c2' ? { ulid, name: 'Meta do ano' } : undefined,
  }),
}));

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

  it('takes the number of another card, once somebody chose it', async () => {
    const user = open('bars');
    await user.click(screen.getByText('Metas'));
    await user.click(screen.getByRole('button', { name: 'Adicionar meta' }));
    await user.selectOptions(
      screen.getByLabelText('De onde vem a meta'),
      'O número de outro cartão',
    );
    expect(style().goals).toEqual([{ value: 100, label: 'Meta' }]);
    await user.type(screen.getByLabelText('Procurar cartão'), 'Meta');
    await user.selectOptions(await screen.findByLabelText('Cartão'), 'Meta do ano');
    expect(JSON.parse(JSON.stringify(style().goals))).toEqual([{ card: 'c2', label: 'Meta' }]);
    expect(screen.getByLabelText('Cartão')).toHaveValue('c2');
    expect(screen.queryByLabelText('Valor da meta')).not.toBeInTheDocument();
    await user.selectOptions(screen.getByLabelText('De onde vem a meta'), 'Um número fixo');
    expect(JSON.parse(JSON.stringify(style().goals))).toEqual([{ value: 0, label: 'Meta' }]);
  });

  it('compares a rule with the number of another card', async () => {
    const user = open('kpis');
    await user.click(screen.getByText('Cores por regra'));
    await user.click(screen.getByRole('button', { name: 'Adicionar cor' }));
    const [rule] = style().conditions!;
    await user.selectOptions(screen.getByLabelText('Comparar com'), 'O número de outro cartão');
    expect(style().conditions).toEqual([rule]);
    await user.selectOptions(
      within(screen.getByRole('group', { name: 'Regra 1' })).getByLabelText('Cartão'),
      'Meta do ano',
    );
    const kept = () => JSON.parse(JSON.stringify(style().conditions));
    expect(kept()).toEqual([{ col: 'total', kind: 'rule', op: '<', card: 'c2', tone: 'neg' }]);
    expect(screen.queryByLabelText('Valor')).not.toBeInTheDocument();
    await user.selectOptions(screen.getByLabelText('Quando o valor'), 'é maior que');
    expect(kept()).toEqual([{ col: 'total', kind: 'rule', op: '>', card: 'c2', tone: 'neg' }]);
    await user.selectOptions(screen.getByLabelText('Quando o valor'), 'está entre');
    expect(kept()[0]).not.toHaveProperty('card');
  });

  it('ends the bands of a gauge at a part of the goal, a column or another card', async () => {
    const user = open('gauge');
    const kept = () => JSON.parse(JSON.stringify(style().zones ?? null));
    await user.selectOptions(screen.getByLabelText('Vermelho até'), 'Uma parte da meta');
    const end = { share: 1, tone: 'pos' };
    expect(kept()).toEqual([{ share: 0.7, tone: 'neg' }, end]);
    const percent = screen.getByLabelText('Porcentagem da meta');
    await user.clear(percent);
    await user.type(percent, '55');
    expect(kept()[0].share).toBe(0.55);
    await user.selectOptions(screen.getByLabelText('Amarelo até'), 'Alvo');
    expect(kept()).toEqual([{ share: 0.55, tone: 'neg' }, { col: 'target', tone: 'warn' }, end]);
    await user.selectOptions(screen.getByLabelText('Amarelo até'), 'O número de outro cartão');
    await user.selectOptions(screen.getByRole('combobox', { name: 'Cartão' }), 'Meta do ano');
    expect(kept()[1]).toEqual({ card: 'c2', tone: 'warn' });
    await user.selectOptions(screen.getByLabelText('Vermelho até'), 'Sem limite');
    await user.selectOptions(screen.getByLabelText('Amarelo até'), 'Sem limite');
    expect(kept()).toBeNull();
  });

  it('takes a goal of the organization, for the number that it is of', async () => {
    const user = userEvent.setup();
    useBuilderStore.getState().init({ kind: 'model', datasetUlid: 'sales' });
    useBuilderStore.getState().addModelMetric('revenue');
    open('line');
    await user.click(screen.getByText('Metas'));
    await user.click(screen.getByRole('button', { name: 'Adicionar meta' }));
    const from = 'De onde vem a meta';
    await user.selectOptions(screen.getByLabelText(from), 'Metas da organização: Meta do time');
    expect(JSON.parse(JSON.stringify(style().goals))).toEqual([{ set: 'g1', label: 'Meta' }]);
    expect(screen.queryByLabelText('Valor da meta')).not.toBeInTheDocument();
    await user.selectOptions(screen.getByLabelText(from), 'Um número fixo');
    expect(JSON.parse(JSON.stringify(style().goals))).toEqual([{ value: 0, label: 'Meta' }]);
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
    useBuilderStore.getState().patchStyle({ axes: { scale: 'log', x: 'Mês' } });
    const user = open('bars');
    await user.click(screen.getByText('Mais opções de visualização'));
    expect(screen.getByLabelText('Escala dos números')).toHaveValue('log');
    await user.selectOptions(screen.getByLabelText('Escala dos números'), 'De potência');
    expect(style().axes).toEqual({ scale: 'power', x: 'Mês' });
    await user.click(screen.getByLabelText('Empilhado até 100%'));
    expect(style().percent).toBe(true);
    expect(style().axes?.scale).toBeUndefined();
    expect(screen.queryByLabelText('Escala dos números')).not.toBeInTheDocument();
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
