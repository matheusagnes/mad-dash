import type { KeyboardEvent } from 'react';
import { getBlockLocale } from './format';

/** Shared by Studio, public pages and embeds without importing Studio i18n. */
export function tableRegionLabel(kind: 'table' | 'pivot', title?: string): string {
  if (title?.trim()) return title;
  const locale = getBlockLocale().split('-')[0];
  const labels = {
    en: { table: 'Results table', pivot: 'Pivot table' },
    es: { table: 'Tabla de resultados', pivot: 'Tabla dinámica' },
    fr: { table: 'Tableau de résultats', pivot: 'Tableau croisé dynamique' },
    pt: { table: 'Tabela de resultados', pivot: 'Tabela dinâmica' },
  };
  return labels[locale === 'en' || locale === 'es' || locale === 'fr' ? locale : 'pt'][kind];
}

export function dataActionLabel(parts: Array<string | undefined>, row?: number): string {
  const locale = getBlockLocale().split('-')[0];
  const prefix =
    locale === 'en'
      ? 'Explore data'
      : locale === 'es'
        ? 'Explorar datos'
        : locale === 'fr'
          ? 'Explorer les données'
          : 'Explorar dados';
  const rowLabel =
    locale === 'en' ? 'row' : locale === 'es' ? 'fila' : locale === 'fr' ? 'ligne' : 'linha';
  return `${prefix}: ${[...parts.filter((part) => part?.trim()), row === undefined ? '' : `${rowLabel} ${row}`].filter(Boolean).join(' · ')}`;
}

/** The properties of a shape that somebody may click. */
export const clickable = (text: string, click: (() => void) | undefined, isFar = false) => ({
  role: click ? 'button' : 'img',
  tabIndex: click ? (isFar ? -1 : 0) : undefined,
  onClick: click,
  onKeyDown:
    click &&
    ((event: KeyboardEvent) => {
      if (event.key !== 'Enter' && event.key !== ' ') return;
      event.preventDefault();
      click();
    }),
  'aria-label': click ? dataActionLabel([text]) : text,
});
