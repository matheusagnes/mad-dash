import { expect, it } from 'vitest';
import type { Block } from '@/shared/blocks/types';
import { cardNumbers, pointNumbers } from '../lib/card-numbers';

it('reads the numbers of a card by the names that the server knows', () => {
  const card = {
    type: 'kpis',
    items: [
      { label: 'Receita', value: '1234.5' },
      { label: 'Vazio', value: '' },
      { label: 'Cidade', value: 'Natal' },
    ],
  } as Block;
  expect(cardNumbers(card)).toEqual([{ label: 'Receita', value: 1234.5, format: undefined }]);
  expect(cardNumbers({ type: 'gauge', value: 91, max: 310 } as Block)).toMatchObject([
    { label: '', value: 91 },
  ]);
  expect(cardNumbers(undefined)).toEqual([]);
});

it('reads the point of a chart that was clicked, without the gaps', () => {
  const line = {
    type: 'line',
    xLabels: ['2026-12-01', '2027-01-01'],
    series: [
      { name: 'Receita', color: '', points: [7, 0], missing: [1] },
      { name: 'Pedidos', color: '', points: [1, 2] },
    ],
  } as Block;
  expect(pointNumbers(line, 1)).toEqual({
    numbers: [{ label: 'Pedidos', value: 2, format: undefined }],
    point: '2027-01-01',
  });
  const bar = { type: 'bar', horizontal: false, data: [{ label: 'sul', value: 30 }] } as Block;
  expect(pointNumbers(bar, 0)).toMatchObject({ numbers: [{ label: '', value: 30 }], point: 'sul' });
  expect(pointNumbers(bar, 9)).toEqual({ numbers: [] });
});
