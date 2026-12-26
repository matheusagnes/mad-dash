/**
 * The closed set of icons a dashboard tab may carry, WITH their path data.
 *
 * Why the paths live here instead of an import: the embed and public-page
 * entries may not pull an icon library (their whole point is a lean graph),
 * and a published dashboard must look pixel-identical to the studio. One
 * dependency-free glyph module, imported by all three, gives both at once —
 * so the STUDIO uses these too, never lucide, for tab icons.
 *
 * Why a curated allowlist and not an open string: every name needs hand-copied
 * path data, so an open set is physically impossible; and it bounds what
 * the server accepts, which keeps a hostile layout_json from smuggling an
 * arbitrary string into an <svg> name lookup.
 *
 * MIRROR OF `Icons` in backend-go/engine/dashboard — same names, same order. A test
 * fails the build if the two drift.
 *
 * Paths are 24×24 stroke outlines in the lucide idiom (ISC). A glyph needing
 * more than one subpath lists them as separate strings.
 */
export const TAB_ICONS = [
  'layout-dashboard',
  'trending-up',
  'shopping-cart',
  'store',
  'users',
  'user-check',
  'handshake',
  'wallet',
  'banknote',
  'percent',
  'target',
  'package',
  'truck',
  'map-pin',
  'building',
  'briefcase',
  'calendar',
  'clock',
  'chart-pie',
  'chart-bar',
  'chart-line',
  'table',
  'star',
  'flag',
] as const;

export type TabIcon = (typeof TAB_ICONS)[number];

export const TAB_ICON_PATHS: Record<TabIcon, string[]> = {
  'layout-dashboard': ['M3 3h8v8H3zM13 3h8v5h-8zM13 12h8v9h-8zM3 15h8v6H3z'],
  'trending-up': ['M3 17l6-6 4 4 8-8', 'M15 7h6v6'],
  'shopping-cart': [
    'M3 4h2l2.6 11.2a2 2 0 0 0 2 1.6h7.7a2 2 0 0 0 2-1.5L21 8H6',
    'M10 20a1 1 0 1 0 0-.01M18 20a1 1 0 1 0 0-.01',
  ],
  store: ['M4 9h16v11H4zM3 9l1.6-5h14.8L21 9', 'M9 20v-6h6v6'],
  users: ['M16 20v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2', 'M9 10a4 4 0 1 0 0-8 4 4 0 0 0 0 8', 'M17 3.5a4 4 0 0 1 0 7.7M22 20v-2a4 4 0 0 0-3-3.8'],
  'user-check': ['M15 20v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2', 'M9 10a4 4 0 1 0 0-8 4 4 0 0 0 0 8', 'M16 11l2 2 4-4'],
  handshake: ['M11 17l2 2a1.4 1.4 0 0 0 2-2', 'M13.8 15.2l2.4 2.4a1.4 1.4 0 0 0 2-2l-6-6', 'M3 11l3.6-3.6a2 2 0 0 1 2.8 0L12 10l-2.5 2.5a1.8 1.8 0 0 0 2.5 2.5L15 12l6 6'],
  wallet: ['M3 7a2 2 0 0 1 2-2h12v4', 'M3 7v10a2 2 0 0 0 2 2h14a2 2 0 0 0 2-2v-6a2 2 0 0 0-2-2H5a2 2 0 0 1-2-2', 'M17 13v.01'],
  banknote: ['M2 6h20v12H2z', 'M12 15a3 3 0 1 0 0-6 3 3 0 0 0 0 6', 'M6 12v.01M18 12v.01'],
  percent: ['M19 5L5 19', 'M7.5 5a2.5 2.5 0 1 0 0 5 2.5 2.5 0 0 0 0-5M16.5 14a2.5 2.5 0 1 0 0 5 2.5 2.5 0 0 0 0-5'],
  target: ['M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18', 'M12 8a4 4 0 1 0 0 8 4 4 0 0 0 0-8', 'M12 11.5v.01'],
  package: ['M21 8l-9-5-9 5v8l9 5 9-5V8z', 'M3 8l9 5 9-5M12 13v8'],
  truck: ['M3 6h10v10H3zM13 10h4l4 3v3h-8', 'M7 19a1.6 1.6 0 1 0 0-3.2M18 19a1.6 1.6 0 1 0 0-3.2'],
  'map-pin': ['M12 21s7-5.6 7-11a7 7 0 1 0-14 0c0 5.4 7 11 7 11z', 'M12 12.5a2.5 2.5 0 1 0 0-5 2.5 2.5 0 0 0 0 5'],
  building: ['M4 21V4a1 1 0 0 1 1-1h9a1 1 0 0 1 1 1v17', 'M15 9h4a1 1 0 0 1 1 1v11', 'M8 7h3M8 11h3M8 15h3M3 21h18'],
  briefcase: ['M3 8h18v12H3z', 'M9 8V6a2 2 0 0 1 2-2h2a2 2 0 0 1 2 2v2', 'M3 13h18'],
  calendar: ['M4 6h16v15H4z', 'M8 3v4M16 3v4M4 11h16'],
  clock: ['M12 3a9 9 0 1 0 0 18 9 9 0 0 0 0-18', 'M12 7v5l3 2'],
  'chart-pie': ['M21 12A9 9 0 1 1 12 3v9h9z'],
  'chart-bar': ['M4 20V10M10 20V4M16 20v-7M22 20H2'],
  'chart-line': ['M3 3v18h18', 'M7 14l4-4 3 3 5-6'],
  table: ['M3 4h18v16H3z', 'M3 10h18M3 15h18M9 4v16'],
  star: ['M12 3l2.8 5.7 6.2.9-4.5 4.4 1 6.2-5.5-2.9-5.5 2.9 1-6.2L3 9.6l6.2-.9z'],
  flag: ['M5 21V4', 'M5 4h11l-1.5 4L16 12H5'],
};

/** Whether an unknown string names an allowed icon (mirrors the sanitizer). */
export function isTabIcon(value: unknown): value is TabIcon {
  return typeof value === 'string' && (TAB_ICONS as readonly string[]).includes(value);
}
