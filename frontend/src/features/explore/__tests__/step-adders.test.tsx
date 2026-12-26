import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import type { CatalogItem } from '@/features/widgets/lib/model-fields';
import { StepAdders } from '../components/StepAdders';
import { StepTrail } from '../components/StepTrail';
import { saveSpec } from '../lib/question-spec';
import { decodeQuestion, encodeQuestion } from '../lib/url-state';
import { useExploreStore } from '../store';
import type { ExploreQuestion } from '../types';

const catalog: CatalogItem[] = [
  { kind: 'metric', name: 'revenue', label: 'Receita', type: 'number', origin: '__metrics__' },
  { kind: 'metric', name: 'orders', label: 'Pedidos', type: 'number', origin: '__metrics__' },
  { kind: 'field', name: 'seller', label: 'Vendedor', type: 'string', origin: 'orders' },
];

beforeEach(async () => {
  await i18n.changeLanguage('pt-BR');
  useExploreStore.getState().hydrate({
    source: { kind: 'dataset', datasetUlid: 'model', dataSourceUlid: null, table: null },
    steps: [
      { id: 'g', kind: 'group', field: 'seller' },
      { id: 'a', kind: 'aggregate', metric: 'revenue' },
    ],
    viz: 'table',
  });
});

function Explorer() {
  const question = useExploreStore((s) => s.question);
  return (
    <>
      <StepAdders question={question} catalogs={[catalog]} dataSourceUlid={null} />
      <StepTrail question={question} catalogs={[catalog]} dataSourceUlid={null} sourceName={null} />
    </>
  );
}

it('filters what was summarized, and the link of the question keeps it', async () => {
  const user = userEvent.setup();
  render(<Explorer />);
  await user.click(screen.getByRole('button', { name: 'Filtrar' }));
  await user.click(screen.getByRole('combobox', { name: 'Campo' }));
  expect(screen.queryByRole('option', { name: 'Pedidos' })).toBeNull(); // not in the question
  await user.click(await screen.findByRole('option', { name: 'Receita' }));
  await user.type(screen.getByLabelText('Valor'), '10000');
  await user.click(screen.getByRole('button', { name: 'Aplicar' }));

  const question: ExploreQuestion = useExploreStore.getState().question;
  const filters = [{ field: 'revenue', op: '>', value: 10000 }];
  expect(saveSpec(question)).toMatchObject({ query: { filters, metrics: ['revenue'] } });
  const again = decodeQuestion(encodeQuestion(question));
  expect(again && saveSpec(again)).toMatchObject({ query: { filters } });
  expect(screen.getByText(/Receita .*10000/)).toBeInTheDocument();
});
