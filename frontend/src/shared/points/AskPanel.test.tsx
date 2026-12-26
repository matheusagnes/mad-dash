import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { createInstance } from 'i18next';
import { useRef } from 'react';
import { I18nextProvider, initReactI18next } from 'react-i18next';
import { expect, it, vi } from 'vitest';
import { backTo, carried, opened } from '../table/reading';
import { type Askable, AskPanel } from './AskPanel';
import { addPointTexts } from './texts';

const i18n = createInstance();
void i18n.use(initReactI18next).init({ lng: 'en', resources: {} });
addPointTexts(i18n);

const may: Askable = {
  metrics: ['revenue', 'orders', 'ticket', 'pieces', 'margin'].map((metric) => ({
    metric,
    label: metric,
  })),
  fields: [
    { field: 'product', label: 'Product', type: 'string' },
    { field: 'day', label: 'Day', type: 'date' },
    { field: 'total', label: 'Total', type: 'number' },
  ],
  now: { metrics: ['revenue'], by: [{ field: 'product' }], type: 'bar' },
};

function show(ask?: Parameters<typeof AskPanel>[0]['ask']) {
  const onAsk = vi.fn();
  function Card() {
    const button = useRef<HTMLButtonElement>(null);
    return (
      <I18nextProvider i18n={i18n}>
        <button ref={button} type="button">
          card
        </button>
        <AskPanel at={button} may={may} ask={ask} onAsk={onAsk} onClose={() => {}} />
      </I18nextProvider>
    );
  }
  render(<Card />);
  return onAsk;
}

it('starts from what the card asks, and sends another question', async () => {
  const user = userEvent.setup();
  const onAsk = show();
  expect(screen.getByRole('checkbox', { name: 'revenue' })).toBeChecked();
  expect(screen.queryByRole('button', { name: 'Back to the card' })).not.toBeInTheDocument();

  await user.click(screen.getByRole('checkbox', { name: 'orders' }));
  await user.selectOptions(screen.getByRole('combobox', { name: 'Group by' }), 'day');
  await user.selectOptions(screen.getByRole('combobox', { name: 'Period' }), 'week');
  await user.selectOptions(screen.getByRole('combobox', { name: 'Show as' }), 'line');
  await user.click(screen.getByRole('button', { name: 'Add a condition' }));
  await user.selectOptions(screen.getByRole('combobox', { name: 'Field' }), 'total');
  await user.selectOptions(screen.getByRole('combobox', { name: 'Comparison' }), '>=');
  await user.type(screen.getByRole('spinbutton', { name: 'Value' }), '20.5');
  await user.click(screen.getByRole('button', { name: 'Ask' }));
  expect(onAsk).toHaveBeenCalledWith({
    metrics: ['revenue', 'orders'],
    by: [{ field: 'day', bucket: 'week' }],
    type: 'line',
    where: [{ field: 'total', op: '>=', value: 20.5 }],
  });
});

it('takes no more numbers than the server does, and none is no question', async () => {
  const user = userEvent.setup();
  show();
  for (const name of ['orders', 'ticket', 'pieces']) {
    await user.click(screen.getByRole('checkbox', { name }));
  }
  expect(screen.getByRole('checkbox', { name: 'margin' })).toBeDisabled();
  for (const name of ['revenue', 'orders', 'ticket', 'pieces']) {
    await user.click(screen.getByRole('checkbox', { name }));
  }
  expect(screen.getByRole('button', { name: 'Ask' })).toBeDisabled();
});

it('goes back to the card, and keeps a condition without a value', async () => {
  const user = userEvent.setup();
  const ask = { ...may.now, where: [{ field: 'product', op: 'is_null' }] };
  const onAsk = show(ask);
  expect(screen.queryByLabelText('Value')).not.toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: 'Ask' }));
  expect(onAsk).toHaveBeenLastCalledWith(ask);
  await user.click(screen.getByRole('button', { name: 'Back to the card' }));
  expect(onAsk).toHaveBeenLastCalledWith(undefined);
});

it('stays with the clicks, and with other filters', () => {
  const ask = may.now;
  const step = { at: { '@0': 'pen' }, records: 'revenue' };
  const reading = opened({ ask, page: 3 }, step);
  expect(reading).toEqual({ ask, path: [step] });
  expect(backTo(reading, 0)).toEqual({ ask });
  expect(carried(reading)).toEqual({ ask });
});
