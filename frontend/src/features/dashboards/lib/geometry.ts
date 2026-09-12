import { GRID_COLS, itemKey, itemsForTab } from './layout';
import type { AnyLayoutItem, LayoutDoc } from '../types';

export type CardGeometry = Pick<AnyLayoutItem, 'x' | 'y' | 'w' | 'h'>;
export type GeometryError = 'bounds' | 'collision' | 'changed';
export function sameGeometry(a: CardGeometry, b: CardGeometry): boolean {
  return a.x === b.x && a.y === b.y && a.w === b.w && a.h === b.h;
}
export function overlaps(a: CardGeometry, b: CardGeometry): boolean {
  return a.x < b.x + b.w && a.x + a.w > b.x && a.y < b.y + b.h && a.y + a.h > b.y;
}
export function geometryIsValid(g: CardGeometry): boolean {
  return (
    [g.x, g.y, g.w, g.h, g.y + g.h].every(Number.isSafeInteger) &&
    g.x >= 0 &&
    g.y >= 0 &&
    g.w >= 1 &&
    g.h >= 1 &&
    g.h <= 40 &&
    g.x + g.w <= GRID_COLS
  );
}
/** Physical siblings; untagged/unknown-tab cards belong to the first tab. */
export function geometrySiblings(doc: LayoutDoc, item: AnyLayoutItem): AnyLayoutItem[] {
  const tabId = doc.tabs.some((tab) => tab.id === item.tabId)
    ? item.tabId!
    : (doc.tabs[0]?.id ?? null);
  return itemsForTab(doc, tabId);
}
export function geometryError(
  doc: LayoutDoc,
  key: string,
  geometry: CardGeometry,
): GeometryError | null {
  const item = doc.items.find((item) => itemKey(item) === key);
  if (!item) return 'changed';
  if (!geometryIsValid(geometry)) return 'bounds';
  return geometrySiblings(doc, item).some(
    (other) => itemKey(other) !== key && overlaps(geometry, other),
  )
    ? 'collision'
    : null;
}
