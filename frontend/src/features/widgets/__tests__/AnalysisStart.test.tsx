import { screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { HttpResponse, http } from 'msw';
import { useLocation } from 'react-router';
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { renderWithProviders } from '@/features/dashboards/__tests__/test-utils';
import { ExplorePage } from '@/features/explore/pages/ExplorePage';
import { saveSession, loadSession } from '@/features/explore/lib/url-state';
import { useExploreStore } from '@/features/explore/store';
import { emptyQuestion } from '@/features/explore/types';
import { setupTestServer } from '@/test/msw';
import { KindChooserDialog } from '../pages/WidgetListPage';
import { WidgetNewPage } from '../pages/WidgetBuilderPage';

setupTestServer(
  http.get('*/api/v1/datasets', () => HttpResponse.json({ data: [] })),
  http.get('*/api/v1/datasources', () => HttpResponse.json({ data: [] })),
);

function Location() {
  const location = useLocation();
  return (
    <output data-testid="destination">
      {location.pathname}
      {location.search}
    </output>
  );
}

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
beforeEach(() => {
  useExploreStore.getState().reset();
  sessionStorage.clear();
});

describe('visual-first analysis creation', () => {
  it('starts a visual analysis without selecting a connection or creating a model', async () => {
    renderWithProviders(
      <>
        <KindChooserDialog open onOpenChange={vi.fn()} />
        <Location />
      </>,
    );
    expect(screen.getByRole('button', { name: /Visual, sem SQL/ })).toHaveAttribute(
      'aria-pressed',
      'true',
    );
    expect(screen.getByRole('button', { name: 'Começar' })).toBeEnabled();
    await userEvent.setup().click(screen.getByRole('button', { name: 'Começar' }));
    expect(screen.getByTestId('destination')).toHaveTextContent('/explore?new=1');
  });

  it('keeps SQL available as an explicit choice requiring a source', async () => {
    renderWithProviders(<KindChooserDialog open onOpenChange={vi.fn()} />);
    await userEvent.setup().click(screen.getByRole('button', { name: /^SQL/ }));
    expect(screen.getByRole('combobox', { name: 'Conexão' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Começar' })).toBeDisabled();
  });

  it('routes an unqualified creation link to a fresh visual analysis', async () => {
    renderWithProviders(
      <>
        <WidgetNewPage />
        <Location />
      </>,
      { route: '/widgets/new' },
    );
    await waitFor(() =>
      expect(screen.getByTestId('destination')).toHaveTextContent('/explore?new=1'),
    );
  });

  it('does not restore an old question for an explicit new analysis and offers tables without models', async () => {
    const old = emptyQuestion();
    old.source.datasetUlid = 'previous-analysis';
    saveSession(old);
    renderWithProviders(<ExplorePage />, { route: '/explore?new=1' });
    await waitFor(() =>
      expect(screen.getByRole('tab', { name: 'Tabelas' })).toHaveAttribute('aria-selected', 'true'),
    );
    expect(useExploreStore.getState().question.source.datasetUlid).toBeNull();
    expect(loadSession()?.source.datasetUlid).toBeNull();
  });
});
