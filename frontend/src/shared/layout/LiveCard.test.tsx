import { act, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import '@/app/i18n';
import { LiveCard, type LiveShown } from './LiveCard';

const shown = (value: string): LiveShown => ({
  block: { type: 'kpis', items: [{ label: 'Dólar (venda)', value, sub: '24/12/2026 · BCB' }] },
  source: {
    name: 'Banco Central do Brasil',
    url: 'https://dadosabertos.bcb.gov.br/',
    license: 'ODbL',
  },
  checkedAt: '2026-12-26T15:00:00Z',
});

afterEach(() => vi.useRealTimers());

it('says who publishes the numbers, and asks again while it stays open', async () => {
  vi.useFakeTimers();
  const load = vi.fn().mockResolvedValueOnce(shown('5.67')).mockRejectedValue(new Error('gone'));
  await act(async () => void render(<LiveCard title="Câmbio" ask="quotes=usd" load={load} />));
  expect(load).toHaveBeenCalledWith('quotes=usd', expect.any(String));
  expect(screen.getByText('5.67')).toBeInTheDocument();
  const source = screen.getByRole('link', { name: 'Banco Central do Brasil' });
  expect(source).toHaveAttribute('href', 'https://dadosabertos.bcb.gov.br/');
  expect(source.parentElement).toHaveTextContent('ODbL');

  // What is on the screen stays when the source stops.
  await act(async () => void (await vi.advanceTimersByTimeAsync(31 * 60 * 1000)));
  expect(load).toHaveBeenCalledTimes(2);
  expect(screen.getByText('5.67')).toBeInTheDocument();
});

it('lets the reader try again when nothing came', async () => {
  const load = vi.fn().mockRejectedValueOnce(new Error('gone')).mockResolvedValue(shown('6.01'));
  render(<LiveCard title="" ask="quotes=eur" load={load} />);
  fireEvent.click(await screen.findByRole('button'));
  expect(await screen.findByText('6.01')).toBeInTheDocument();
});
