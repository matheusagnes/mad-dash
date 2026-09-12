import { beforeEach, expect, it } from 'vitest';
import { useEditorStore } from '../editor-store';
import { geometryError, geometryIsValid } from './geometry';
import { appendWidget } from './layout';
import type { LayoutDoc } from '../types';

const doc: LayoutDoc = {
  tabs: [
    { id: 'one', title: 'One' },
    { id: 'two', title: 'Two' },
  ],
  items: [
    {
      widget: 'first',
      x: 0,
      y: 0,
      w: 6,
      h: 4,
      bindings: { country: { target: 'param', param: 'country' } },
      style: { hideTitle: true },
    },
    { kind: 'text', id: 'note', text: 'Keep this text', variant: 'text', x: 6, y: 0, w: 6, h: 2 },
    { widget: 'other-tab', tabId: 'two', x: 0, y: 6, w: 12, h: 4 },
  ],
};
beforeEach(() => {
  useEditorStore.getState().enterEdit('dashboard', doc);
});
it.each([
  { x: -1, y: 0, w: 6, h: 4 },
  { x: 8, y: 0, w: 6, h: 4 },
  { x: 0, y: -1, w: 6, h: 4 },
  { x: 0, y: 0.5, w: 6, h: 4 },
  { x: 0, y: Infinity, w: 6, h: 4 },
  { x: 0, y: Number.MAX_SAFE_INTEGER, w: 6, h: 4 },
  { x: 0, y: 0, w: 0, h: 4 },
  { x: 0, y: 0, w: 6, h: 41 },
])('rejects invalid authored coordinates %#', (geometry) => {
  expect(geometryIsValid(geometry)).toBe(false);
});

it('preserves other tabs and every non-geometry property, including legacy first-tab ownership', () => {
  const state = useEditorStore.getState();
  // A wider typed object must not overwrite unrelated placement metadata.
  const target = { x: 0, y: 6, w: 12, h: 3, style: { hideTitle: false } };
  expect(
    state.updateItemGeometry('first', target, { session: state.editSession, item: doc.items[0] }),
  ).toBeNull();
  expect(useEditorStore.getState().draftLayout).toEqual([
    { ...doc.items[0], x: 0, y: 6, w: 12, h: 3 },
    doc.items[1],
    doc.items[2],
  ]);
  expect(useEditorStore.getState().dirty).toBe(true);
});

it('rejects overlap on the same tab, permits touching edges and respects unknown-tab fallback', () => {
  expect(geometryError(doc, 'first', { x: 6, y: 0, w: 6, h: 4 })).toBe('collision');
  expect(geometryError(doc, 'first', { x: 6, y: 2, w: 6, h: 4 })).toBeNull();
  const fallback = {
    ...doc,
    items: doc.items.map((item) => ('id' in item ? { ...item, tabId: 'missing' } : item)),
  };
  expect(geometryError(fallback, 'first', { x: 6, y: 1, w: 6, h: 4 })).toBe('collision');
});

it('keeps invalid and unchanged submissions out of autosave', () => {
  const state = useEditorStore.getState();
  const expected = { session: state.editSession, item: doc.items[0] };
  expect(state.updateItemGeometry('first', doc.items[0], expected)).toBeNull();
  expect(state.updateItemGeometry('first', { x: 6, y: 0, w: 6, h: 4 }, expected)).toBe('collision');
  state.applyLayout(doc.items.slice(0, 2));
  expect(useEditorStore.getState()).toMatchObject({ dirty: false, revision: 0 });
});

it('refuses a stale position or editing session and preserves the new work', () => {
  const state = useEditorStore.getState();
  const expected = { session: state.editSession, item: doc.items[0] };
  state.updateItemGeometry('first', { x: 0, y: 7, w: 6, h: 4 }, expected);
  expect(state.updateItemGeometry('first', { x: 0, y: 8, w: 6, h: 4 }, expected)).toBe('changed');
  expect(useEditorStore.getState().draftLayout?.[0].y).toBe(7);
  state.enterEdit('different', doc);
  expect(state.updateItemGeometry('first', { x: 0, y: 8, w: 6, h: 4 }, expected)).toBe('changed');
  expect(useEditorStore.getState().draftLayout).toEqual(doc.items);
});

it('places a new card beside the last one only when that space is actually free', () => {
  const uneven = {
    tabs: [],
    items: [
      { widget: 'tall', x: 6, y: 0, w: 6, h: 12 },
      {
        kind: 'text' as const,
        id: 'note',
        variant: 'text' as const,
        text: 'note',
        x: 0,
        y: 4,
        w: 6,
        h: 2,
      },
    ],
  };
  expect(appendWidget(uneven, 'new').at(-1)).toMatchObject({ x: 0, y: 12, w: 6, h: 4 });
  expect(uneven.items[0].y).toBe(0);
});
