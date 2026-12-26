/** The brand in the studio, and the look of a dashboard inside of it. */
import { useEffect, useLayoutEffect } from 'react';
import { apiUrl } from '@/lib/http';
import {
  type Brand,
  fontCss,
  inBothModes,
  isColor,
  type Look,
  lookCss,
  type Shades,
  showIcon,
  writeStyle,
} from '@/shared/look';

export const APP_NAME: string = import.meta.env.VITE_APP_NAME ?? 'mad-dash';

/** The components of the studio take colors as "hue saturation% lightness%". */
export function hslOf(hex: string): string {
  const [r, g, b] = [1, 3, 5].map((at) => parseInt(hex.slice(at, at + 2), 16) / 255);
  const max = Math.max(r, g, b);
  const min = Math.min(r, g, b);
  const spread = max - min;
  const lightness = (max + min) / 2;
  const saturation = spread === 0 ? 0 : spread / (1 - Math.abs(2 * lightness - 1));
  const turn =
    spread === 0
      ? 0
      : max === r
        ? ((g - b) / spread + 6) % 6
        : max === g
          ? (b - r) / spread + 2
          : (r - g) / spread + 4;
  const round = (n: number) => Math.round(n * 10) / 10;
  return `${round(turn * 60)} ${round(saturation * 100)}% ${round(lightness * 100)}%`;
}

function triplets(colors: Record<string, string>): Record<string, string> {
  return Object.fromEntries(
    Object.entries(colors)
      .filter(([, color]) => isColor(color))
      .map(([name, color]) => [name, hslOf(color)]),
  );
}

/** The buttons and highlights of the interface. */
export function brandCss(brand: Brand | null | undefined): string {
  const accent = brand?.accent;
  if (!accent) return '';
  const of = (color: string, on: string) =>
    triplets({ '--primary': color, '--primary-foreground': on, '--ring': color });
  return inBothModes(of(accent.light, accent.onLight), of(accent.dark, accent.onDark));
}

/** What the product has behind and in a card, and the texts on it. */
const OURS = { light: ['#ffffff', '#1c2433'], dark: ['#151b28', '#e6eaf2'] } as const;

const isPainted = (shades: Shades, [surface, ink]: readonly [string, string]) =>
  shades.page !== surface || shades.surface !== surface || shades.ink !== ink;

/** The dashboard is in an element with the class `md-look`; what is around it stays as it was. */
export function dashboardCss(look: Look | null | undefined): string {
  if (!look) return '';
  const of = (shades: Shades) =>
    triplets({
      '--background': shades.page,
      '--foreground': shades.ink,
      '--card': shades.surface,
      '--card-foreground': shades.ink,
      '--secondary': shades.surface2,
      '--secondary-foreground': shades.ink2,
      '--muted-bg': shades.surface2,
      '--muted-foreground': shades.muted,
      '--accent': shades.surface2,
      '--accent-foreground': shades.ink,
      '--border': shades.line,
      '--input': shades.line,
      '--primary': shades.accent,
      '--primary-foreground': shades.onAccent,
      '--ring': shades.accent,
    });
  const parts = [lookCss(look, true), inBothModes(of(look.light), of(look.dark), ' .md-look')];
  if (look.radius !== undefined) parts.push(`.md-look{--radius:${Number(look.radius)}px;}`);
  if (isPainted(look.light, OURS.light) || isPainted(look.dark, OURS.dark)) {
    parts.push(
      '.md-look{padding:12px;border-radius:8px;background:hsl(var(--background));color:hsl(var(--foreground));}',
    );
  }
  // Over the ones of the organization, which are in the element itself.
  const palette = (look.palette ?? []).filter(isColor).slice(0, 6);
  if (palette.length > 0) {
    parts.push(`:root{${palette.map((color, i) => `--c-${i + 1}:${color} !important;`).join('')}}`);
  }
  return parts.join('\n');
}

/** Dresses the interface: colors, font, the title and the icon of the tab. */
export function useStudioBrand(brand: Brand | null | undefined): void {
  useEffect(() => {
    const base = apiUrl('');
    writeStyle('brand', brandCss(brand));
    writeStyle('font', fontCss(brand, base));
    showIcon(brand, base);
    document.title = brand?.name ?? APP_NAME;
    return () => {
      writeStyle('brand', '');
      writeStyle('font', '');
      showIcon(null, base);
      document.title = APP_NAME;
    };
  }, [brand]);
}

/** While a dashboard is on the screen. Before the charts, which read the colors to draw. */
export function useDashboardLook(look: Look | null | undefined): void {
  const css = dashboardCss(look);
  useLayoutEffect(() => {
    writeStyle('look', css);
    return () => writeStyle('look', '');
  }, [css]);
}
