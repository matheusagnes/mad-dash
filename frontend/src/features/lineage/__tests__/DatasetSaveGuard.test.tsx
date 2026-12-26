/** The dialog that a refused save opens. Which parts are in it is decided by the server. */
import { screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { ApiError } from '@/lib/http';
import type { BrokenRef } from '../components/BrokenRefs';
import { useDatasetSaveGuard } from '../components/DatasetSaveGuard';
import { renderWithProviders, WIDGET_ULID } from './test-utils';

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});

const widget = {
  id: `widget:${WIDGET_ULID}`,
  type: 'widget' as const,
  ulid: WIDGET_ULID,
  name: 'Receita por país',
  href: `/widgets/${WIDGET_ULID}/edit`,
  meta: {},
};
const consequences: BrokenRef[] = [
  { kind: 'field', name: 'country', change: 'removed', usedBy: [widget], hidden: 0 },
  { kind: 'metric', name: 'revenue', change: 'changed', usedBy: [widget], hidden: 1 },
  { kind: 'dataset', name: 'Vendas', change: 'changed', usedBy: [], hidden: 2 },
];

function refusal(code: string) {
  return new ApiError(409, code, 'x', { consequences });
}

function Host({
  answers,
  onSave,
  onError,
}: Record<'onSave' | 'onError', (it: unknown) => void> & { answers: string }) {
  const guard = useDatasetSaveGuard();
  const save = () => {
    onSave(false);
    if (!guard.catches(refusal(answers), () => onSave(true))) onError(answers);
  };
  return (
    <>
      <button onClick={save}>Salvar</button>
      {guard.dialog}
    </>
  );
}

async function press(answers: string) {
  const onSave = vi.fn();
  const onError = vi.fn();
  renderWithProviders(<Host answers={answers} onSave={onSave} onError={onError} />);
  await userEvent.click(screen.getByRole('button', { name: 'Salvar' }));
  return { onSave, onError };
}

it('names the parts and the widgets, and saves only when told again', async () => {
  const { onSave } = await press('version.breaks');
  const parts = screen.getAllByRole('listitem').map((item) => item.textContent);
  expect(parts).toEqual([
    'Campo “country”Receita por país',
    'Métrica “revenue” — outros númerosReceita por país, mais 1 que você não pode ver',
    'Todo o modelo “Vendas” — outros númerosmais 2 que você não pode ver',
  ]);
  expect(screen.getAllByRole('link')[0]).toHaveAttribute('href', widget.href);
  expect(onSave.mock.calls).toEqual([[false]]);
  await userEvent.click(screen.getByRole('button', { name: 'Salvar mesmo assim' }));
  expect(onSave.mock.calls).toEqual([[false], [true]]);
  expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
});

it('does not save when it is cancelled', async () => {
  const { onSave } = await press('version.breaks');
  await userEvent.click(screen.getByRole('button', { name: 'Cancelar' }));
  expect(onSave).toHaveBeenCalledTimes(1);
});

it('leaves the other errors to the page', async () => {
  const { onError } = await press('dataset.invalid_expression');
  expect(onError).toHaveBeenCalledOnce();
  expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument();
});
