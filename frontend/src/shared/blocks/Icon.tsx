// Minimal inline SVG icon set (stroke currentColor) — local substitute for the
// reference project's shared/Icon.tsx so shared/blocks stays self-contained.
// Only the icons the block renderers actually use are kept.

const PATHS: Record<string, string> = {
  spark: 'M12 3l1.9 5.1L19 10l-5.1 1.9L12 17l-1.9-5.1L5 10l5.1-1.9z',
  cross: 'M6 6l12 12M18 6L6 18',
  dot: 'M12 11v2M11 12h2',
  check: 'M5 12l4 4 10-10',
  alert: 'M12 4l9 16H3L12 4zM12 10v4M12 17v.5',
  shield: 'M12 3l7 3v5c0 4.5-3 7.5-7 9-4-1.5-7-4.5-7-9V6l7-3z',
  // ⓘ — the circle is drawn as two arcs so the whole glyph stays ONE path,
  // which is all this renderer emits.
  search: 'M21 21l-5-5M17 10a7 7 0 11-14 0 7 7 0 0114 0',
  info: 'M12 3a9 9 0 100 18 9 9 0 000-18zM12 11v5M12 7.6v.4',
};

const FILLED = new Set(['spark']);

export function Icon({ name, size = 16 }: { name: string; size?: number }) {
  const fill = FILLED.has(name);
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill={fill ? 'currentColor' : 'none'}
      stroke={fill ? 'none' : 'currentColor'}
      strokeWidth="1.8"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      <path d={PATHS[name] ?? ''} />
    </svg>
  );
}
