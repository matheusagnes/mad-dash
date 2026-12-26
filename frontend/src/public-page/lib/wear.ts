import { type Brand, fontCss, type Look, lookCss, showIcon, writeStyle } from '@/shared/look';

/** Puts on the page the colors, the font and the icon that the organization chose. */
export function wear(look: Look | undefined, brand: Brand | undefined, base: string): void {
  writeStyle('look', look ? lookCss(look) : '');
  writeStyle('font', fontCss(brand, base));
  showIcon(brand, base);
  if (look && look.mode !== 'auto') document.documentElement.setAttribute('data-theme', look.mode);
}
