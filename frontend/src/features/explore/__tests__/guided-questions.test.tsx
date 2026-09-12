import { render, screen, within, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, it, expect } from 'vitest';
import i18n from '@/app/i18n';
import type { CatalogItem } from '@/features/widgets/lib/model-fields';
import { GuidedQuestions } from '../components/GuidedQuestions';
import { QuestionSummary } from '../components/QuestionSummary';
import { guidedPlan } from '../lib/guided-question';
import { catalogFromTable, localizedTableCatalog } from '../lib/catalog';
import { saveSpec } from '../lib/question-spec';
import { useExploreStore } from '../store';
import type { ExploreQuestion } from '../types';

const catalog: CatalogItem[] = [
  {
    kind: 'metric',
    name: 'revenue',
    label: 'Receita confirmada',
    type: 'number',
    origin: '__metrics__',
  },
  { kind: 'field', name: 'day', label: 'Data do pedido', type: 'date', origin: 'orders' },
  { kind: 'field', name: 'seller', label: 'Vendedor', type: 'string', origin: 'orders' },
];
const question: ExploreQuestion = {
  source: { kind: 'dataset', datasetUlid: 'model', dataSourceUlid: null, table: null },
  steps: [],
  viz: 'table',
};
beforeEach(async () => {
  await i18n.changeLanguage('pt-BR');
  useExploreStore.getState().hydrate(question);
});

it.each([false, true])(
  'returns focus to the actual opener after Escape or Cancel (compact=%s)',
  async (compact) => {
    render(<GuidedQuestions question={question} catalog={catalog} compact={compact} />);
    const trigger = screen.getByRole('button', {
      name: compact ? 'Perguntas guiadas' : 'Acompanhar ao longo do tempo',
    });
    const user = userEvent.setup();
    await user.click(trigger);
    await user.keyboard('{Escape}');
    await waitFor(() => expect(trigger).toHaveFocus());
    await user.click(trigger);
    await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Cancelar' }));
    await waitFor(() => expect(trigger).toHaveFocus());
  },
);

it('requires explicit fields, explains the monthly calculation and applies one undoable question', async () => {
  render(<GuidedQuestions question={question} catalog={catalog} />);
  await userEvent.click(screen.getByRole('button', { name: 'Acompanhar ao longo do tempo' }));
  const dialog = screen.getByRole('dialog');
  const apply = within(dialog).getByRole('button', { name: 'Gerar análise' });
  expect(apply).toBeDisabled();
  await userEvent.selectOptions(
    within(dialog).getByRole('combobox', { name: 'O que medir' }),
    'revenue',
  );
  expect(apply).toBeDisabled();
  expect(within(dialog).queryByRole('option', { name: 'Vendedor' })).not.toBeInTheDocument();
  await userEvent.selectOptions(
    within(dialog).getByRole('combobox', { name: 'Qual data usar' }),
    'day',
  );
  expect(within(dialog).getByRole('status')).toHaveTextContent(
    'Receita confirmada por Data do pedido, agrupado em Mês',
  );
  expect(useExploreStore.getState().question.steps).toEqual([]);
  await userEvent.click(apply);
  expect(saveSpec(useExploreStore.getState().question)).toMatchObject({
    query: {
      dimensions: [{ field: 'day', bucket: 'month' }],
      metrics: ['revenue'],
      orderBy: [{ ref: 'day', dir: 'asc' }],
    },
    display: { type: 'line' },
  });
  useExploreStore.getState().undo();
  expect(useExploreStore.getState().question).toEqual(question);
  useExploreStore.getState().redo();
  expect(useExploreStore.getState().question.viz).toBe('line');
});

it('retains an existing filter while replacing projections with a deterministic top ten', async () => {
  const previous: ExploreQuestion = {
    ...question,
    steps: [
      {
        kind: 'filter',
        id: 'keep',
        field: 'seller',
        fieldType: 'string',
        op: '=',
        value: 'Ana',
        value2: '',
      },
      { kind: 'group', id: 'old', field: 'day', bucket: 'year' },
      { kind: 'limit', id: 'limit', n: 2 },
    ],
  };
  useExploreStore.getState().hydrate(previous);
  render(<GuidedQuestions question={previous} catalog={catalog} />);
  await userEvent.click(screen.getByRole('button', { name: 'Comparar os 10 maiores grupos' }));
  await userEvent.selectOptions(screen.getByRole('combobox', { name: 'O que medir' }), 'revenue');
  await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Comparar por' }), 'seller');
  expect(screen.getByText(/filtros atuais serão mantidos/)).toBeVisible();
  expect(screen.getByText(/substitui medidas, agrupamentos/)).toBeVisible();
  await userEvent.click(screen.getByRole('button', { name: 'Gerar análise' }));
  const next = useExploreStore.getState().question;
  expect(next.steps[0]).toEqual(previous.steps[0]);
  expect(saveSpec(next)).toMatchObject({
    query: {
      dimensions: [{ field: 'seller' }],
      metrics: ['revenue'],
      filters: [{ field: 'seller', op: '=', value: 'Ana' }],
      orderBy: [
        { ref: 'revenue', dir: 'desc' },
        { ref: 'seller', dir: 'asc' },
      ],
      limit: 10,
    },
    display: { type: 'bar' },
  });
  useExploreStore.getState().undo();
  expect(useExploreStore.getState().question).toEqual(previous);
});

it('does not invent a date from a text field, and cancel leaves the question untouched', async () => {
  render(
    <GuidedQuestions question={question} catalog={catalog.filter((item) => item.name !== 'day')} />,
  );
  expect(screen.getByRole('button', { name: 'Acompanhar ao longo do tempo' })).toBeDisabled();
  await userEvent.click(screen.getByRole('button', { name: 'Ver um indicador geral' }));
  await userEvent.selectOptions(screen.getByRole('combobox', { name: 'O que medir' }), 'revenue');
  await userEvent.click(screen.getByRole('button', { name: 'Cancelar' }));
  expect(useExploreStore.getState().question).toEqual(question);
  expect(
    guidedPlan({ intent: 'trend', metric: 'revenue', field: 'seller', bucket: 'month' }, catalog),
  ).toBeNull();
  expect(
    guidedPlan({ intent: 'total', metric: 'nonexistent', field: '', bucket: 'month' }, catalog),
  ).toBeNull();
});

it('localizes generated metrics without changing collision-safe references or author labels', () => {
  const raw = catalogFromTable({
    name: 'orders',
    type: 'table',
    rowCount: 0,
    indexes: [],
    columns: [
      {
        name: 'rows',
        type: 'REAL',
        isPrimary: false,
        isForeign: false,
        allowNull: true,
        references: null,
      },
    ],
  });
  const localized = localizedTableCatalog(raw, i18n.getFixedT('pt-BR', 'explore'));
  expect(localized.find((item) => item.name === 'row_count')?.label).toBe(
    'Quantidade de registros',
  );
  expect(localized.find((item) => item.name === 'sum_rows')?.label).toBe('Soma de Rows');
  expect(localized.map((item) => item.name)).toEqual(raw.map((item) => item.name));
  render(
    <QuestionSummary
      question={{
        ...question,
        steps: [
          { id: 'm', kind: 'aggregate', metric: 'revenue' },
          { id: 'g', kind: 'group', field: 'day', bucket: 'month' },
        ],
      }}
      catalog={catalog}
    />,
  );
  expect(screen.getByLabelText('Pergunta atual')).toHaveTextContent(
    'Receita confirmada, agrupado por Data do pedido',
  );
});
