import { describe, expect, it } from 'vitest';
import type {
  AnyLayoutItem,
  DashboardFilterDef,
  DashboardTab,
  LayoutItem,
  TextItem,
} from '../types';
import { diffDashboard, EMPTY_DOC, textTitle, type DashboardDoc } from './diff';

const item = (widget: string, over: Partial<LayoutItem> = {}): LayoutItem => ({
  widget,
  x: 0,
  y: 0,
  w: 6,
  h: 4,
  ...over,
});

const filter = (key: string, over: Partial<DashboardFilterDef> = {}): DashboardFilterDef => ({
  key,
  label: key,
  type: 'text',
  ...over,
});

const doc = (layout: LayoutItem[] = [], filters: DashboardFilterDef[] = []): DashboardDoc => ({
  layout,
  filters,
});

describe('diffDashboard', () => {
  it('returns no changes for identical documents (key order independent)', () => {
    const published = doc(
      [item('w1', { bindings: { country: { target: 'param', param: 'c' } } })],
      [filter('country', { type: 'select', options: [{ value: 'BR', label: 'BR' }] })],
    );
    // Same content, different key insertion order in nested objects.
    const draft = doc(
      [
        {
          h: 4,
          w: 6,
          y: 0,
          x: 0,
          widget: 'w1',
          bindings: { country: { param: 'c', target: 'param' } },
        },
      ],
      [
        {
          type: 'select',
          options: [{ label: 'BR', value: 'BR' }],
          label: 'country',
          key: 'country',
        },
      ],
    );
    expect(diffDashboard(published, draft)).toEqual([]);
  });

  it('detects widget_added', () => {
    expect(diffDashboard(doc([item('w1')]), doc([item('w1'), item('w2', { y: 4 })]))).toEqual([
      { type: 'widget_added', widget: 'w2' },
    ]);
  });

  it('detects widget_removed', () => {
    expect(diffDashboard(doc([item('w1'), item('w2', { y: 4 })]), doc([item('w2', { y: 4 })]))).toEqual([
      { type: 'widget_removed', widget: 'w1' },
    ]);
  });

  it('detects widget_moved with from/to coordinates', () => {
    expect(diffDashboard(doc([item('w1')]), doc([item('w1', { x: 6, y: 2 })]))).toEqual([
      { type: 'widget_moved', widget: 'w1', from: { x: 0, y: 0 }, to: { x: 6, y: 2 } },
    ]);
  });

  it('detects widget_resized with from/to size', () => {
    expect(diffDashboard(doc([item('w1')]), doc([item('w1', { w: 12, h: 6 })]))).toEqual([
      { type: 'widget_resized', widget: 'w1', from: { w: 6, h: 4 }, to: { w: 12, h: 6 } },
    ]);
  });

  it('reports a move AND a resize of the same widget as two changes', () => {
    const changes = diffDashboard(doc([item('w1')]), doc([item('w1', { x: 3, w: 9 })]));
    expect(changes.map((c) => c.type).sort()).toEqual(['widget_moved', 'widget_resized']);
  });

  it('detects filter_added / filter_removed', () => {
    expect(diffDashboard(doc([], [filter('a')]), doc([], [filter('b')]))).toEqual([
      { type: 'filter_added', key: 'b' },
      { type: 'filter_removed', key: 'a' },
    ]);
  });

  it('detects filter_changed on a def edit', () => {
    expect(
      diffDashboard(
        doc([], [filter('country')]),
        doc([], [filter('country', { label: 'País', required: true })]),
      ),
    ).toEqual([{ type: 'filter_changed', key: 'country' }]);
  });

  it('reports a binding change as filter_changed carrying the widget', () => {
    const published = doc([item('w1')], [filter('country')]);
    const draft = doc(
      [item('w1', { bindings: { country: { target: 'ignore' } } })],
      [filter('country')],
    );
    expect(diffDashboard(published, draft)).toEqual([
      { type: 'filter_changed', key: 'country', widget: 'w1' },
    ]);
  });

  it('diffs against EMPTY_DOC: everything in the draft is an addition', () => {
    const draft = doc([item('w1'), item('w2', { y: 4 })], [filter('country')]);
    expect(diffDashboard(EMPTY_DOC, draft)).toEqual([
      { type: 'widget_added', widget: 'w1' },
      { type: 'widget_added', widget: 'w2' },
      { type: 'filter_added', key: 'country' },
    ]);
  });
});

// ---- tabs, text cards and legacy-shape tolerance ----

const text = (id: string, over: Partial<TextItem> = {}): TextItem => ({
  kind: 'text',
  id,
  text: 'nota',
  variant: 'text',
  x: 0,
  y: 0,
  w: 12,
  h: 2,
  ...over,
});

const tabbed = (
  tabs: DashboardTab[],
  items: AnyLayoutItem[],
  filters: DashboardFilterDef[] = [],
): DashboardDoc => ({ layout: { tabs, items }, filters });

describe('diffDashboard — layout shapes', () => {
  it('a legacy list and the equivalent tab-less document are the SAME document', () => {
    const legacy: DashboardDoc = { layout: [item('w1')], filters: [] };
    const current = tabbed([], [item('w1')]);
    expect(diffDashboard(legacy, current)).toEqual([]);
    expect(diffDashboard(current, legacy)).toEqual([]);
  });

  it('compares a legacy published side against a tabbed draft', () => {
    const published: DashboardDoc = { layout: [item('w1')], filters: [] };
    const draft = tabbed(
      [{ id: 't1', title: 'Visão geral' }],
      [item('w1', { tabId: 't1' })],
    );
    expect(diffDashboard(published, draft)).toEqual([
      { type: 'tab_added', id: 't1', title: 'Visão geral' },
      // Pinning an item to a tab moves it — the cell is not where it was.
      { type: 'widget_moved', widget: 'w1', from: { x: 0, y: 0 }, to: { x: 0, y: 0 } },
    ]);
  });
});

describe('diffDashboard — tabs', () => {
  const t1 = { id: 't1', title: 'Um' };
  const t2 = { id: 't2', title: 'Dois' };

  it('reports added, removed and renamed tabs', () => {
    const published = tabbed([t1, t2], []);
    const draft = tabbed([{ ...t1, title: 'Resumo' }, { id: 't3', title: 'Novo' }], []);
    expect(diffDashboard(published, draft)).toEqual([
      { type: 'tab_added', id: 't3', title: 'Novo' },
      { type: 'tab_removed', id: 't2', title: 'Dois' },
      { type: 'tab_renamed', id: 't1', title: 'Resumo', from: 'Um' },
    ]);
  });

  it('reordering tabs alone is not a change (order is not identity)', () => {
    expect(diffDashboard(tabbed([t1, t2], []), tabbed([t2, t1], []))).toEqual([]);
  });

  it('moving a widget across tabs is a widget_moved', () => {
    const published = tabbed([t1, t2], [item('w1', { tabId: 't1' })]);
    const draft = tabbed([t1, t2], [item('w1', { tabId: 't2' })]);
    expect(diffDashboard(published, draft)).toEqual([
      { type: 'widget_moved', widget: 'w1', from: { x: 0, y: 0 }, to: { x: 0, y: 0 } },
    ]);
  });
});

describe('diffDashboard — text cards', () => {
  it('reports added / removed / changed cards with a readable title', () => {
    const published = tabbed([], [text('a', { text: '## Receita' }), text('b')]);
    const draft = tabbed([], [text('a', { text: '## Receita bruta' }), text('c', { text: 'novo' })]);

    expect(diffDashboard(published, draft)).toEqual([
      { type: 'text_added', id: 'c', title: 'novo' },
      { type: 'text_removed', id: 'b', title: 'nota' },
      // The title strips markdown markers so the change list stays readable.
      { type: 'text_changed', id: 'a', title: 'Receita bruta' },
    ]);
  });

  it('a text card is never mistaken for a widget', () => {
    const published = tabbed([], [item('w1')]);
    const draft = tabbed([], [item('w1'), text('a')]);
    expect(diffDashboard(published, draft)).toEqual([{ type: 'text_added', id: 'a', title: 'nota' }]);
  });

  it('geometry and variant changes count as text_changed', () => {
    const published = tabbed([], [text('a')]);
    expect(diffDashboard(published, tabbed([], [text('a', { h: 6 })]))).toEqual([
      { type: 'text_changed', id: 'a', title: 'nota' },
    ]);
    expect(diffDashboard(published, tabbed([], [text('a', { variant: 'heading' })]))).toEqual([
      { type: 'text_changed', id: 'a', title: 'nota' },
    ]);
  });

  it('an untitled card yields an empty title (the UI falls back)', () => {
    const changes = diffDashboard(tabbed([], []), tabbed([], [text('a', { text: '   ' })]));
    expect(changes).toEqual([{ type: 'text_added', id: 'a', title: '' }]);
  });
});

describe('textTitle', () => {
  it('strips leading markdown markers and truncates long lines', () => {
    expect(textTitle(text('a', { text: '## Olá\nresto' }))).toBe('Olá');
    expect(textTitle(text('a', { text: '- item um' }))).toBe('item um');
    expect(textTitle(text('a', { text: '\n\n> citação' }))).toBe('citação');
    expect(textTitle(text('a', { text: 'x'.repeat(60) }))).toBe(`${'x'.repeat(40)}…`);
    expect(textTitle(text('a', { text: '' }))).toBe('');
  });
});
