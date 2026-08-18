// Which language an embedded dashboard speaks, and in which order.
//
//   1. the HOST (host:init.locale) — an explicit decision by whoever put the
//      iframe on their page, and the only party that knows what the
//      surrounding page reads like;
//   2. the WORKSPACE that published the dashboard (`locale` on the bootstrap
//      document) — the widget names, axis labels and card titles inside the
//      frame are already in that language;
//   3. the reader's browser, which is what the instance booted on.
//
// Rule 2 is the fix: before it, a pt-BR dashboard embedded without a host
// locale relabelled its own chrome in the visitor's browser language.
import { render } from '@testing-library/react';
import { I18nextProvider } from 'react-i18next';
import { beforeEach, describe, expect, it } from 'vitest';
import { getBlockLocale, setBlockLocale } from '@/shared/blocks/format';
import { EmbedApp } from '../EmbedApp';
import { embedI18n } from '../i18n';
import { useEmbedStore } from '../store';
import type { EmbedDashboard } from '../types';

function seed({
  hostLocale = null as string | null,
  dashboardLocale = null as string | null,
}) {
  const dashboard: EmbedDashboard = {
    name: 'Receita mensal',
    layout: [],
    filters: [],
    widgets: [],
    locale: dashboardLocale,
  };
  useEmbedStore.setState({
    status: 'ready',
    apiBase: '/api/embed/v1',
    dashboardUlid: 'DASH1',
    token: 'tok-1',
    locale: hostLocale,
    dashboard,
    cells: {},
    filterValues: {},
    fullscreenId: null,
    error: null,
  });
}

function renderApp() {
  return render(
    <I18nextProvider i18n={embedI18n}>
      <EmbedApp />
    </I18nextProvider>,
  );
}

beforeEach(async () => {
  await embedI18n.changeLanguage('en');
  setBlockLocale('en-US');
});

describe('EmbedApp — locale precedence', () => {
  it('speaks the workspace language when the host states none', async () => {
    seed({ dashboardLocale: 'pt-BR' });
    renderApp();

    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(embedI18n.language).toBe('pt-BR');
    // …and numbers follow the words: the block renderers read their own
    // module-level locale, pushed through the same effect.
    expect(getBlockLocale()).toBe('pt-BR');
  });

  it('lets the host override the workspace', async () => {
    seed({ hostLocale: 'es-MX', dashboardLocale: 'pt-BR' });
    renderApp();

    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(embedI18n.language).toBe('es');
    // The FULL tag reaches Intl — es-MX groups as 1,234.56.
    expect(getBlockLocale()).toBe('es-MX');
  });

  it('leaves the browser in charge when neither states a language', async () => {
    seed({});
    renderApp();

    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(embedI18n.language).toBe('en');
    expect(getBlockLocale()).toBe('en-US');
  });
});
