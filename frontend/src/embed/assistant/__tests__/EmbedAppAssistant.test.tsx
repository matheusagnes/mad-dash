// The capability gate, checked at the level that owns it: EmbedApp.
//
// meta.ai travels on the dashboard response and becomes `aiEnabled`. When it
// is false the panel must not merely be hidden — the lazy chunk must never be
// requested at all, which is exactly what "the element is never rendered"
// means for a React.lazy boundary (its import only fires on first render).
import { render, screen } from '@testing-library/react';
import { beforeEach, describe, expect, it } from 'vitest';
import { I18nextProvider } from 'react-i18next';
import { EmbedApp } from '../../EmbedApp';
import { embedI18n } from '../../i18n';
import { useEmbedStore } from '../../store';
import type { EmbedDashboard } from '../../types';

const LAUNCHER = 'Open the dashboard assistant';

function seed(aiEnabled: boolean | undefined) {
  const dashboard: EmbedDashboard = {
    name: 'Dash',
    layout: [],
    filters: [],
    widgets: [],
    aiEnabled,
  };
  useEmbedStore.setState({
    status: 'ready',
    apiBase: '/api/embed/v1',
    dashboardUlid: 'DASH1',
    token: 'tok-1',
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
});

describe('EmbedApp — assistant capability gate', () => {
  it('does not render the assistant when aiEnabled is false', () => {
    seed(false);
    renderApp();
    expect(screen.queryByRole('button', { name: LAUNCHER })).not.toBeInTheDocument();
  });

  it('does not render the assistant when the flag is absent altogether', () => {
    seed(undefined);
    renderApp();
    expect(screen.queryByRole('button', { name: LAUNCHER })).not.toBeInTheDocument();
  });

  it('mounts the lazily-loaded panel once the token carries the capability', async () => {
    seed(true);
    renderApp();
    // Nothing on the first paint (Suspense fallback is deliberately null) —
    // the launcher appears only after the chunk resolves.
    expect(await screen.findByRole('button', { name: LAUNCHER })).toBeInTheDocument();
  });
});
