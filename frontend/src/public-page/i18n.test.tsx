/**
 * Public-page locale resolution (jsdom — the module reads window.location and
 * navigator at import time).
 *
 * `?lang=` on a shared link wins, then the browser of the visitor, and then the
 * organization, for who speaks none of our languages. The page that asks for the
 * password and the dashboard after it must not speak two languages.
 * The Intl tag deliberately stays finer-grained than the copy bundle.
 */
import { afterEach, describe, expect, it } from 'vitest';
import { getBlockLocale, setBlockLocale } from '@/shared/blocks/format';
import { applyPublishedLocale, detectLocale, formattingLocale, publicI18n } from './i18n';

afterEach(async () => {
  await publicI18n.changeLanguage('pt-BR');
});

describe('public-page i18n — detectLocale', () => {
  it('lets ?lang= override the browser', () => {
    expect(detectLocale('?lang=es', 'pt-BR')).toBe('es');
    expect(detectLocale('?lang=en', 'pt-BR')).toBe('en');
    expect(detectLocale('?lang=pt', 'en-US')).toBe('pt-BR');
  });

  it('speaks as the visitor does, and as the organization to who speaks another language', () => {
    expect(detectLocale('', 'en-US', 'pt-BR')).toBe('en');
    expect(detectLocale('', 'es-MX', 'pt-BR')).toBe('es');
    expect(detectLocale('', 'ja-JP', 'es')).toBe('es');
    expect(detectLocale('?lang=en', 'pt-BR', 'pt-BR')).toBe('en');
    expect(detectLocale('', 'ja-JP', null)).toBe('en');
  });

  it('collapses regional tags and falls back to en', () => {
    expect(detectLocale('', 'es-MX')).toBe('es');
    expect(detectLocale('', 'es-419')).toBe('es');
    expect(detectLocale('', 'pt-PT')).toBe('pt-BR');
    expect(detectLocale('', 'ja-JP')).toBe('en');
    expect(detectLocale()).toBe('en');
  });
});

describe('public-page i18n — formattingLocale', () => {
  it('keeps the full tag so numbers stay regional', () => {
    // es-MX groups as 1,234.56 while the es copy bundle is shared with es-ES.
    expect(formattingLocale('', 'es-MX')).toBe('es-MX');
    expect(formattingLocale('?lang=es-AR', 'en-US')).toBe('es-AR');
  });

  it('falls back to the resolved bundle when the visitor stated nothing', () => {
    expect(formattingLocale('', '')).toBe('en');
  });
});

describe('public-page i18n — bundles', () => {
  it('answers in Spanish and ships the same key set in all three locales', async () => {
    await publicI18n.changeLanguage(detectLocale('?lang=es-CL'));

    expect(publicI18n.language).toBe('es');
    expect(publicI18n.t('pub:loading')).toBe('Cargando dashboard…');
    expect(publicI18n.t('pub:foot.version', { version: 7 })).toBe('versión publicada 7');

    const keys = (locale: string) =>
      Object.keys(publicI18n.getResourceBundle(locale, 'pub') as object).sort();
    expect(keys('es')).toEqual(keys('pt-BR'));
    expect(keys('en')).toEqual(keys('pt-BR'));
  });
});

describe('public-page i18n — applyPublishedLocale', () => {
  afterEach(() => setBlockLocale('pt-BR'));

  it('adopts the language of the organization for copy AND for numbers', () => {
    applyPublishedLocale('pt-BR', '', 'ja-JP');

    expect(publicI18n.language).toBe('pt-BR');
    expect(publicI18n.t('pub:foot.readonly')).toBe('Visualização pública somente leitura');
    expect(getBlockLocale()).toBe('pt-BR');
  });

  it('leaves who speaks one of ours, and an explicit ?lang=, alone', () => {
    applyPublishedLocale('pt-BR', '', 'es-MX');
    expect(publicI18n.language).toBe('es');
    expect(getBlockLocale()).toBe('es-MX');

    applyPublishedLocale('pt-BR', '?lang=en', 'es-MX');
    expect(publicI18n.language).toBe('en');
    expect(getBlockLocale()).toBe('en');
  });

  it('speaks English when nobody chose a language that we have', () => {
    applyPublishedLocale(null, '', 'ja-JP');

    expect(publicI18n.language).toBe('en');
    expect(getBlockLocale()).toBe('ja-JP');
  });
});
