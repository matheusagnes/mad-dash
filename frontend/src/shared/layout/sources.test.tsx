import { fireEvent, render, screen } from '@testing-library/react';
import i18next from 'i18next';
import { initReactI18next } from 'react-i18next';
import { beforeAll, describe, expect, it, vi } from 'vitest';
import type { Block } from '../blocks/types';
import { ScenarioSelect } from '../filters/ScenarioSelect';
import { addFilterTexts } from '../filters/texts';
import { PageCard } from './PageCard';
import { type Scenario, sourcesIn, together } from './sources';
import { Spots } from './Spots';

beforeAll(async () => {
  await i18next.use(initReactI18next).init({ lng: 'en', resources: {} });
  addFilterTexts(i18next);
});

const kpis = (value: string): Block => ({ type: 'kpis', items: [{ label: 'n', value }] });

describe('the widgets of a dashboard', () => {
  it('are the ones of every card and of every picture', () => {
    const bindings = { uf: { target: 'ignore' } };
    expect(
      sourcesIn([
        { widget: 'a', with: [{ widget: 'b', bindings }] },
        { kind: 'text', spots: [{ widget: 'c', x: 1, y: 2 }] },
        { kind: 'text' },
      ]).map(({ widget }) => widget),
    ).toEqual(['a', 'b', 'c']);
  });
});

describe('together', () => {
  const first = {
    status: 'ready',
    name: 'A',
    block: kpis('1'),
    meta: { rowCount: 1, drill: { mode: 'filter' }, points: {} },
  };

  it('is the first widget with the others, and nobody clicks on it', () => {
    const card = together(first, [{ status: 'ready', name: 'B', block: kpis('2') }]);
    expect(card?.block).toMatchObject({ items: [{ value: '1' }, { value: '2' }] });
    expect(card?.meta).toEqual({ rowCount: 1 });
  });

  it('says which one it does not have', () => {
    const card = together(first, [{ status: 'error', name: 'Secret' }]);
    expect(card?.block).toMatchObject({
      items: [{ value: '1' }],
      notices: [{ reason: 'not_together', count: 1, examples: ['Secret'] }],
    });
  });

  it('is the first one as it is when that one fails or is alone', () => {
    const failed = { ...first, status: 'error' };
    expect(together(failed, [{ block: kpis('2') }])).toBe(failed);
    expect(together(first, [])).toBe(first);
  });
});

describe('numbers over a picture', () => {
  it('are read with their names, and one that failed is a dash', () => {
    render(
      <Spots
        spots={[
          { widget: 'a', x: 10, y: 20, label: '<img src=x onerror=alert(1)>' },
          { widget: 'b', x: 30, y: 40 },
        ]}
        answers={[
          { status: 'ready', name: 'Sales', block: kpis('7') },
          { status: 'error', name: 'Cost' },
        ]}
      />,
    );
    const first = screen.getByRole('group', { name: '<img src=x onerror=alert(1)>: 7' });
    expect(first.querySelector('img')).toBeNull();
    expect(first).toHaveStyle({ left: '10%', top: '20%' });
    expect(screen.getByRole('group', { name: 'Cost: no number' })).toHaveTextContent('–');
  });
});

describe('a page of another site', () => {
  it('cannot leave its frame, nor know where it is', () => {
    render(<PageCard title="Weather" url="https://weather.example/now" />);
    const frame = screen.getByTitle('Weather');
    expect(frame).toHaveAttribute('referrerpolicy', 'no-referrer');
    expect(frame.getAttribute('sandbox')).not.toContain('top-navigation');
  });

  it('is not there when it is closed, or not of the web', () => {
    const { container } = render(
      <>
        <PageCard title="a" url="https://weather.example" closed />
        <PageCard title="b" url="javascript:alert(1)" />
      </>,
    );
    expect(container.querySelector('iframe')).toBeNull();
    expect(screen.getAllByText('This page cannot be shown here.')).toHaveLength(2);
  });
});

describe('scenarios', () => {
  const defs = [
    { key: 'uf', label: 'UF', type: 'text', default: 'SP' },
    { key: 'year', label: 'Year', type: 'text' },
  ];
  const scenarios: Scenario[] = [
    { id: '1', name: 'Good', values: { uf: 'RJ', year: '2027' } },
    { id: '2', name: 'Bad', values: { uf: 'SP' } },
  ];

  it('are the one in effect, and take the place of each other', () => {
    const onApply = vi.fn();
    const { rerender } = render(
      <ScenarioSelect scenarios={scenarios} defs={defs} values={{}} onApply={onApply} />,
    );
    const select = screen.getByRole('combobox', { name: 'Scenario' });
    expect(select).toHaveDisplayValue('Bad');
    fireEvent.change(select, { target: { value: '1' } });
    expect(onApply).toHaveBeenLastCalledWith({ uf: 'RJ', year: '2027' });
    rerender(
      <ScenarioSelect
        scenarios={scenarios}
        defs={defs}
        values={{ uf: 'RJ', year: '2027' }}
        onApply={onApply}
      />,
    );
    fireEvent.change(select, { target: { value: '2' } });
    expect(onApply).toHaveBeenLastCalledWith({ uf: 'SP', year: '' });
  });
});
