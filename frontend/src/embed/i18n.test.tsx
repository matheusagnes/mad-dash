/**
 * Embed locale resolution (jsdom — the module reads navigator.language at
 * import time). The host sends whatever tag its own page runs in, so the
 * mapping has to be tolerant: only the primary subtag may decide, and a
 * language we do not ship must land on en rather than on an empty bundle.
 */
import { afterEach, describe, expect, it } from 'vitest';
import { embedI18n, resolveLocale } from './i18n';

afterEach(async () => {
  await embedI18n.changeLanguage('pt-BR');
});

describe('embed i18n — resolveLocale', () => {
  it('collapses every regional tag onto the bundle that speaks it', () => {
    expect(resolveLocale('pt-BR')).toBe('pt-BR');
    expect(resolveLocale('pt')).toBe('pt-BR');
    expect(resolveLocale('PT-pt')).toBe('pt-BR');
    expect(resolveLocale('es')).toBe('es');
    expect(resolveLocale('es-MX')).toBe('es');
    expect(resolveLocale('ES-419')).toBe('es');
    expect(resolveLocale('fr-CA')).toBe('fr');
    expect(resolveLocale('en-GB')).toBe('en');
  });

  it('falls back to en for an untranslated or absent tag', () => {
    expect(resolveLocale('ja-JP')).toBe('en');
    expect(resolveLocale('')).toBe('en');
    expect(resolveLocale(null)).toBe('en');
    expect(resolveLocale(undefined)).toBe('en');
  });
});

describe('embed i18n — bundles', () => {
  it('answers in Spanish once the host asks for es', async () => {
    await embedI18n.changeLanguage(resolveLocale('es-AR'));

    expect(embedI18n.language).toBe('es');
    expect(embedI18n.t('embed:loading')).toBe('Cargando dashboard…');
    expect(embedI18n.t('embed:filter.clear')).toBe('Limpiar filtros');
  });

  it('ships the same key set in all three locales', () => {
    const keys = (locale: string) =>
      Object.keys(embedI18n.getResourceBundle(locale, 'embed') as object).sort();

    expect(keys('es')).toEqual(keys('pt-BR'));
    expect(keys('fr')).toEqual(keys('pt-BR'));
    expect(keys('en')).toEqual(keys('pt-BR'));
  });
});
