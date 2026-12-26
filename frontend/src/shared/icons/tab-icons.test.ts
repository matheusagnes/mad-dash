// The allowlist and the path table must stay in lockstep: a name with no path
// data renders an invisible icon, and orphan path data is dead weight the
// embed bundle pays for. The server checks that its list is this one.
import { describe, expect, it } from 'vitest';
import { TAB_ICONS, TAB_ICON_PATHS, isTabIcon } from './tab-icons';

describe('tab icons', () => {
  it('every allowed name has non-empty path data, and vice versa', () => {
    expect(Object.keys(TAB_ICON_PATHS).sort()).toEqual([...TAB_ICONS].sort());
    for (const name of TAB_ICONS) {
      expect(TAB_ICON_PATHS[name].length).toBeGreaterThan(0);
      for (const d of TAB_ICON_PATHS[name]) expect(d.trim()).not.toBe('');
    }
  });

  it('names are unique', () => {
    expect(new Set(TAB_ICONS).size).toBe(TAB_ICONS.length);
  });

  it('isTabIcon guards the lookup against anything off the list', () => {
    expect(isTabIcon('store')).toBe(true);
    expect(isTabIcon('skull')).toBe(false);
    expect(isTabIcon(undefined)).toBe(false);
    expect(isTabIcon(42)).toBe(false);
    expect(isTabIcon('constructor')).toBe(false);
  });
});
