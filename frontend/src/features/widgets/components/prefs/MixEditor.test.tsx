import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, beforeEach, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { useBuilderStore } from '../../builder-store';
import { MixEditor } from './MixEditor';

const cards = [
  { ulid: 'A', name: 'Gasto no Meta' },
  { ulid: 'B', name: 'Gasto no Google' },
];
vi.mock('../../queries', async (original) => ({
  ...(await original<typeof import('../../queries')>()),
  useWidgets: () => ({ data: { widgets: cards } }),
  useWidget: (ulid?: string) => ({ data: cards.find((card) => card.ulid === ulid) }),
}));
vi.mock('@/features/formulas/FormulaEditor', () => ({
  FormulaEditor: (props: { label: string; value: string; onChange: (text: string) => void }) => (
    <textarea
      aria-label={props.label}
      value={props.value}
      onChange={(event) => props.onChange(event.target.value)}
    />
  ),
}));

const mix = () => useBuilderStore.getState().draft.display.style.mix;

beforeAll(() => i18n.changeLanguage('pt-BR'));
beforeEach(() => {
  useBuilderStore.getState().setDisplayType('kpis');
  useBuilderStore.getState().patchStyle({ mix: undefined, goals: [{ value: 5 }] });
  render(
    <MixEditor columns={[{ name: 'spend', label: 'Gasto', isNumber: true, isDate: false }]} />,
  );
});

it('adds the number of each card that is chosen, and lets go of it', async () => {
  const user = userEvent.setup();
  await user.click(screen.getByText('Cálculo com outros cartões'));
  await user.selectOptions(screen.getByRole('combobox'), 'A');
  await user.selectOptions(screen.getByRole('combobox'), 'B');
  expect(mix()).toMatchObject({
    formula: 'spend + gasto_no_meta + gasto_no_google',
    cards: { gasto_no_meta: 'A', gasto_no_google: 'B' },
  });
  expect(useBuilderStore.getState().draft.display.style.goals).toBeUndefined();

  await user.click(screen.getByRole('button', { name: 'Tirar Gasto no Meta' }));
  expect(mix()).toEqual({ formula: 'spend + gasto_no_google', cards: { gasto_no_google: 'B' } });
  await user.click(screen.getByRole('button', { name: 'Tirar Gasto no Google' }));
  expect(mix()).toBeUndefined();
});

it('keeps an unfinished calculation to itself', async () => {
  const user = userEvent.setup();
  await user.click(screen.getByText('Cálculo com outros cartões'));
  await user.selectOptions(screen.getByRole('combobox'), 'A');
  await user.clear(screen.getByLabelText('Conta'));
  expect(mix()?.formula).toBe('spend + gasto_no_meta');
  expect(screen.getByText(/Use gasto_no_meta na conta/)).toBeInTheDocument();
  await user.type(screen.getByLabelText('Conta'), 'spend / gasto_no_meta');
  expect(mix()?.formula).toBe('spend / gasto_no_meta');
});

it('is only for a number', () => {
  useBuilderStore.getState().patchStyle({ mix: { formula: 'a', cards: { a: 'A' } } });
  useBuilderStore.getState().setDisplayType('bar');
  expect(mix()).toBeUndefined();
});
