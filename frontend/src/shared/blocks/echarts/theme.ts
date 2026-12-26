// ECharts theme resolved from the host's CSS TOKENS — the ECharts canvas/SVG
// does not understand var(--c-1), so we read the computed values off the
// documentElement at render time (and the wrapper re-applies when the host's
// data-theme changes — live dark mode).

import type { BlockFormat, Tone } from '../types';
import { formatCompact } from '../format';

export interface ResolvedTheme {
  palette: string[];
  tones: Record<Tone, string>;
  ink: string;
  ink2: string;
  muted: string;
  grid: string;
  surface: string;
  line: string;
  font: string;
}

// The six categorical slots defined by tokens.css / embed.css. Earlier revisions
// listed --c-pos/--c-warn/--c-neg here; those tokens have never existed (the
// signal colors are --pos/--warn/--neg), so slots 4-6 silently fell back to the
// hardcoded defaults below while --c-4/-5/-6 went unused.
const FALLBACK_PALETTE = ['#3565e8', '#12a5a0', '#e8930c', '#8b5cf6', '#db4d8e', '#5f9c14'];
const TOKEN_PALETTE = ['--c-1', '--c-2', '--c-3', '--c-4', '--c-5', '--c-6'];

let withoutPage: Record<string, string> = {};

/** The variables for the server, which draws charts and has no page to read them from. */
export function setThemeVariables(variables: Record<string, string>): void {
  withoutPage = variables;
}

function cssVar(name: string, fallback: string): string {
  if (typeof window === 'undefined') return withoutPage[name] || fallback;
  const v = getComputedStyle(document.documentElement).getPropertyValue(name).trim();
  return v || fallback;
}

/** Resolve ANY color coming from the block: "var(--c-1)" → computed color. */
export function resolveColor(c: string | undefined, fallback: string): string {
  if (!c) return fallback;
  const m = /^var\((--[a-z0-9-]+)\)$/i.exec(c.trim());
  const slot = m ? TOKEN_PALETTE.indexOf(m[1]) : -1;
  return m ? cssVar(m[1], FALLBACK_PALETTE[slot] ?? fallback) : c;
}

export function resolveTheme(): ResolvedTheme {
  const palette = TOKEN_PALETTE.map((t, i) =>
    cssVar(t, FALLBACK_PALETTE[i]),
  );
  return {
    palette,
    tones: {
      pos: cssVar('--pos', '#166534'),
      warn: cssVar('--warn', '#92400e'),
      neg: cssVar('--neg', '#b91c1c'),
      neutral: cssVar('--muted', '#526176'),
    },
    ink: cssVar('--ink', '#1f2430'),
    ink2: cssVar('--ink-2', '#3d4457'),
    muted: cssVar('--muted', '#8a91a5'),
    grid: cssVar('--grid', '#e7eaf2'),
    surface: cssVar('--surface', '#ffffff'),
    line: cssVar('--line', '#dfe3ee'),
    font: cssVar('--font-sans', 'Inter, system-ui, sans-serif'),
  };
}

/**
 * Compact number for chart tooltips/labels: 3142 → "3,1 mil".
 *
 * Delegates to the shared formatter so a chart honours the same locale AND
 * the same currency/percent descriptor as the table beside it. Intl's own
 * compact notation replaces the hand-rolled mi/mil suffixes — it is
 * locale-correct ("3.1K" in en, "3,1 mil" in pt-BR) instead of pt-BR-only.
 */
export function fmtBR(n: number, format?: BlockFormat): string {
  return formatCompact(n, format);
}

/** Shared defaults (rounded dark tooltip, lean grid). */
export function baseOption(t: ResolvedTheme): Record<string, unknown> {
  return {
    color: t.palette,
    textStyle: { fontFamily: t.font, color: t.ink2 },
    tooltip: {
      backgroundColor: 'rgba(23, 26, 34, 0.94)',
      borderWidth: 0,
      padding: [8, 12],
      textStyle: { color: '#fff', fontSize: 12, fontFamily: t.font },
      confine: true,
    },
    animationDuration: 380,
    animationEasing: 'cubicOut',
  };
}
