/**
 * How an organization wants its pages to look. The server makes every color, so that the studio,
 * a public link and an embed have the same ones, all of them checked to be readable.
 */

export interface Shades {
  page: string;
  surface: string;
  surface2: string;
  ink: string;
  ink2: string;
  muted: string;
  line: string;
  grid: string;
  accent: string;
  /** The accent, for a text. */
  strong: string;
  onAccent: string;
  pos: string;
  warn: string;
  neg: string;
}

export interface Look {
  mode: 'auto' | 'light' | 'dark';
  light: Shades;
  dark: Shades;
  radius?: number;
  spacing?: 'compact' | 'normal' | 'wide';
  palette?: string[];
}

export interface BrandImage {
  url: string;
  width: number;
  height: number;
}

export interface Brand {
  name?: string;
  logo?: BrandImage;
  logoDark?: BrandImage;
  icon?: BrandImage;
  font?: { url: string; family: string };
  accent?: { light: string; dark: string; onLight: string; onDark: string };
}

/** Who answers the questions of whoever sees a dashboard, when the organization chose. */
export interface AssistantFace {
  name?: string;
  icon?: BrandImage;
}

const VARIABLES: Record<string, keyof Shades> = {
  '--page': 'page',
  '--surface': 'surface',
  '--surface-2': 'surface2',
  '--ink': 'ink',
  '--ink-2': 'ink2',
  '--muted': 'muted',
  '--line': 'line',
  '--grid': 'grid',
  '--accent-strong': 'strong',
  '--pos': 'pos',
  '--warn': 'warn',
  '--neg': 'neg',
};

const GAPS = { compact: 8, normal: 12, wide: 20 };

/** The pixels between two cards. */
export const gapOf = (look: Look | null | undefined): number => GAPS[look?.spacing ?? 'normal'];

const HEX = /^#[0-9a-f]{6}$/i;
const FILE = /^\/api\/public\/v1\/brand\/[0-9a-z]{26}$/i;

/** Only what is a color goes into a style. */
export const isColor = (text: unknown): text is string =>
  typeof text === 'string' && HEX.test(text);

/** Rules for the light and for the dark mode, whoever chose it: the page or the device. */
export function inBothModes(
  light: Record<string, string>,
  dark: Record<string, string>,
  inside = '',
): string {
  const body = (values: Record<string, string>) =>
    Object.entries(values)
      .map(([name, value]) => `${name}:${value};`)
      .join('');
  return [
    `:root${inside}{${body(light)}}`,
    `@media (prefers-color-scheme:dark){:root:not([data-theme='light'])${inside}{${body(dark)}}}`,
    `:root[data-theme='dark']${inside}{${body(dark)}}`,
  ].join('\n');
}

function colorsOf(shades: Shades): Record<string, string> {
  return Object.fromEntries(
    Object.entries(VARIABLES)
      .map(([name, shade]) => [name, shades[shade]] as const)
      .filter(([, color]) => isColor(color)),
  );
}

/** What the page of a visitor needs. In the studio, --accent is of the interface. */
export function lookCss(look: Look, isStudio = false): string {
  const of = (shades: Shades) => ({
    ...colorsOf(shades),
    ...(isColor(shades.accent) ? { [isStudio ? '--c-1' : '--accent']: shades.accent } : {}),
    ...(isColor(shades.onAccent) ? { '--on-accent': shades.onAccent } : {}),
  });
  const { radius } = look;
  const round =
    typeof radius === 'number' && radius >= 0 && radius <= 24
      ? `:root{--r-sm:${Math.min(radius, 6)}px;--r-md:${radius}px;--r-lg:${radius}px;}`
      : '';
  return `${inBothModes(of(look.light), of(look.dark))}\n${round}:root{--gap:${gapOf(look)}px;}`;
}

/** The font of the brand, for every text of the page. */
export function fontCss(brand: Brand | null | undefined, base: string): string {
  const url = brand?.font?.url;
  if (!url || !FILE.test(url)) return '';
  return (
    `@font-face{font-family:'brand font';src:url('${base}${url}');font-display:swap;}` +
    `:root{--font-sans:'brand font',system-ui,-apple-system,'Segoe UI',sans-serif;}`
  );
}

/** Where a file of the brand is, or nothing when it is not one. */
export function brandFile(image: BrandImage | undefined, base: string): string | undefined {
  return image && FILE.test(image.url) ? base + image.url : undefined;
}

let changes = 0;

/** Puts rules in the page, in place of the ones with the same name. */
export function writeStyle(name: string, css: string): void {
  if (typeof document === 'undefined') return;
  const id = `md-${name}`;
  const there = document.getElementById(id);
  if (css === (there?.textContent ?? '')) return;
  // The charts draw again when the style of the page changes, and cannot see this element.
  document.documentElement.style.setProperty('--look', String((changes += 1)));
  if (css === '') {
    there?.remove();
    return;
  }
  const style = there ?? document.head.appendChild(document.createElement('style'));
  style.id = id;
  style.textContent = css;
}

/** The tab of the browser has the icon of the brand, or the one of the product again. */
export function showIcon(brand: Brand | null | undefined, base: string): void {
  if (typeof document === 'undefined') return;
  const link = document.querySelector<HTMLLinkElement>("link[rel~='icon']");
  if (!link) return;
  link.dataset.ours ??= link.getAttribute('href') ?? '';
  const href = brandFile(brand?.icon, base);
  link.href = href ?? link.dataset.ours;
  if (href) link.removeAttribute('type');
}
