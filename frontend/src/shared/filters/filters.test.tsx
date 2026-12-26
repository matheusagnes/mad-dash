import { act, fireEvent, render, renderHook, screen, waitFor } from '@testing-library/react';
import { createInstance } from 'i18next';
import { initReactI18next } from 'react-i18next';
import { describe, expect, it, vi } from 'vitest';
import { ChoiceSelect } from './ChoiceSelect';
import { ManyChoice } from './ManyChoice';
import { type AskChoices, type FilterLike, fillWith, follow, namedOptions } from './filters';
import { addPeriodTexts } from '../period/texts';
import { addFilterTexts } from './texts';
import { useFilterForm } from './useFilterForm';

const i18n = createInstance();
void i18n.use(initReactI18next).init({ lng: 'pt-BR', resources: {} });
addPeriodTexts(i18n);
addFilterTexts(i18n);

const defs: FilterLike[] = [
  { key: 'uf', label: 'UF', type: 'select', choices: { by: [] } },
  { key: 'city', label: 'Cidade', type: 'select', multiple: true, choices: { by: ['uf'] } },
  { key: 'shop', label: 'Loja', type: 'select', choices: { by: ['city'] } },
  { key: 'day', label: 'Dia', type: 'date_range', default: 'last-7-days' },
  { key: 'open', label: 'Aberta', type: 'boolean' },
  { key: 'by', label: 'Agrupar', type: 'period', options: [{ value: 'week', label: 'week' }] },
];
const cities: Record<string, string[]> = { SP: ['Santos', 'Campinas'], RJ: ['Niterói'] };
const shops: Record<string, string[]> = { Santos: ['Porto'], Niterói: ['Barca'] };

/** Answers as the server: only what the filters above leave. */
const answer: AskChoices = async (key, { filters, only }) => {
  const parent = key === 'city' ? filters.uf : (filters.city ?? '');
  const from = key === 'city' ? cities : shops;
  const all = parent
    ? parent.split(',').flatMap((one) => from[one] ?? [])
    : Object.values(from).flat();
  return { values: only ? all.filter((one) => only.includes(one)) : all, truncated: false };
};

describe('filters that depend on others', () => {
  it('drops what is no longer an option, and what depended on it', async () => {
    const before = { uf: '', city: 'Santos,Niterói', shop: 'Porto' };
    expect(await follow(defs, before, { uf: 'RJ' }, answer)).toEqual({
      uf: 'RJ',
      city: 'Niterói',
      shop: '',
    });
    expect(await follow(defs, before, { uf: 'SP' }, answer)).toEqual({ uf: 'SP', city: 'Santos' });
    // Without a state every city is an option.
    expect(await follow(defs, { uf: 'SP', city: 'Santos' }, { uf: '' }, answer)).toEqual({
      uf: '',
    });
  });

  it('changes everything in one go, for one round of queries', async () => {
    const onApply = vi.fn();
    const values = { uf: 'SP', city: 'Santos' };
    const { result } = renderHook(() =>
      useFilterForm({ defs, values, manual: false, ask: answer, onApply }),
    );
    act(() => result.current.change('uf', 'RJ'));
    expect(onApply).not.toHaveBeenCalled();
    await waitFor(() => expect(onApply).toHaveBeenCalledOnce());
    expect(onApply).toHaveBeenCalledWith({ uf: 'RJ', city: '' });
  });

  it('leaves out what nobody could check', async () => {
    const onApply = vi.fn();
    const values = { uf: 'SP', city: 'Santos' };
    const broken: AskChoices = () => Promise.reject(new Error('offline'));
    const { result } = renderHook(() =>
      useFilterForm({ defs, values, manual: false, ask: broken, onApply }),
    );
    act(() => result.current.change('uf', 'RJ'));
    await waitFor(() => expect(onApply).toHaveBeenCalledWith({ uf: 'RJ', city: '' }));
  });

  it('asks for the options with the filters they depend on, and lets them be tried again', async () => {
    const ask = vi.fn(answer).mockRejectedValueOnce(new Error('offline'));
    const onChange = vi.fn();
    render(
      <ChoiceSelect
        def={{ ...defs[1], multiple: false }}
        values={{ uf: 'SP', day: 'today' }}
        ask={ask}
        onChange={onChange}
        selectClass=""
        inputClass=""
      />,
    );
    fireEvent.click(await screen.findByRole('button', { name: 'Tentar de novo' }));
    await screen.findByRole('option', { name: 'Campinas' });
    expect(screen.queryByRole('option', { name: 'Niterói' })).toBeNull();
    expect(ask).toHaveBeenLastCalledWith('city', { filters: { uf: 'SP' }, search: '' });
  });
});

describe('a filter with several choices', () => {
  const city = { ...defs[1], choices: undefined };
  const options = [
    { value: 'Santos', label: 'Santos' },
    { value: 'Niterói', label: 'Niterói' },
  ];
  const show = (value: string) => {
    const onChange = vi.fn();
    render(<ManyChoice def={city} value={value} options={options} onChange={onChange} />);
    fireEvent.click(screen.getByRole('button', { name: /^Cidade:/ }));
    return onChange;
  };

  it('adds an option to the ones that are chosen, and takes them all out', () => {
    const onChange = show('Santos');
    expect(screen.getByRole('checkbox', { name: 'Santos' })).toBeChecked();
    fireEvent.click(screen.getByRole('checkbox', { name: 'Niterói' }));
    expect(onChange).toHaveBeenLastCalledWith('Santos,Niterói');
    fireEvent.click(screen.getByRole('checkbox', { name: 'Santos' }));
    expect(onChange).toHaveBeenLastCalledWith('');
    fireEvent.click(screen.getByRole('button', { name: 'Todos' }));
    expect(onChange).toHaveBeenLastCalledWith('');
  });

  it('keeps on the list what is chosen and is no longer an option', () => {
    const onChange = show('Recife,Santos');
    fireEvent.click(screen.getByRole('checkbox', { name: 'Recife' }));
    expect(onChange).toHaveBeenCalledWith('Santos');
  });

  it('offers the options of the data as boxes too', async () => {
    render(
      <ChoiceSelect
        def={defs[1]}
        values={{ uf: 'SP' }}
        ask={answer}
        onChange={vi.fn()}
        selectClass=""
        inputClass=""
      />,
    );
    fireEvent.click(screen.getByRole('button', { name: 'Cidade: Todos' }));
    expect(await screen.findByRole('checkbox', { name: 'Campinas' })).not.toBeChecked();
  });
});

describe('filters that are applied with a button', () => {
  it('waits for the button, and applies three changes at once', () => {
    const onApply = vi.fn();
    const values = {};
    const { result } = renderHook(() =>
      useFilterForm({ defs, values, manual: true, ask: answer, onApply }),
    );
    act(() => result.current.change('uf', 'SP'));
    act(() => result.current.change('day', 'today'));
    act(() => result.current.change('open', '1'));
    expect(onApply).not.toHaveBeenCalled();
    expect(result.current.waiting).toBe(3);
    act(() => result.current.apply());
    expect(onApply).toHaveBeenCalledOnce();
    expect(onApply).toHaveBeenCalledWith({ uf: 'SP', day: 'today', open: '1' });

    act(() => result.current.change('uf', 'RJ'));
    act(() => result.current.undo());
    expect(result.current.waiting).toBe(0);
    expect(onApply).toHaveBeenCalledOnce();
  });
});

describe('what a filter says in a text', () => {
  it('writes the current value, and leaves alone what is no filter', () => {
    const fill = fillWith(defs, { uf: 'SP', open: '0', by: 'week' }, i18n, '2026-12-26');
    expect(fill('Vendas de {{uf}} e {{ city }}: {{open}}, {{by}}, {{other}}')).toBe(
      'Vendas de SP e Todos: Não, Semana, {{other}}',
    );
    expect(fill('{{day}}')).toBe('Últimos 7 dias');
    expect(namedOptions(defs[5], i18n)).toEqual([{ value: 'week', label: 'Semana' }]);
  });
});
