import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/app/i18n';
import { useBuilderStore } from '../builder-store';
import { BuilderInspector } from './BuilderInspector';
import { PreferencesPanel } from './prefs/PreferencesPanel';

vi.mock('@/features/goals/api', () => ({ useGoals: () => ({ data: [] }) }));

beforeAll(async () => {
  await i18n.changeLanguage('pt-BR');
});
beforeEach(() => {
  useBuilderStore.getState().init({ kind: 'sql', dataSourceUlid: 'source' });
});

describe('task-based analysis inspector', () => {
  it('shows one task at a time without losing visual edits on a tab switch', async () => {
    const user = userEvent.setup();
    render(
      <BuilderInspector
        data={<p>Data controls</p>}
        visual={<PreferencesPanel />}
        interactions={<p>Interaction controls</p>}
      />,
    );
    expect(screen.getByText('Data controls')).toBeVisible();
    expect(screen.queryByLabelText('Título')).not.toBeInTheDocument();
    await user.click(screen.getByRole('tab', { name: 'Visual' }));
    await user.type(screen.getByLabelText('Título'), 'Receita do mês');
    await user.click(screen.getByRole('tab', { name: 'Interações' }));
    expect(screen.getByText('Interaction controls')).toBeVisible();
    expect(screen.queryByText('Data controls')).not.toBeInTheDocument();
    await user.click(screen.getByRole('tab', { name: 'Visual' }));
    expect(screen.getByLabelText('Título')).toHaveValue('Receita do mês');
    expect(useBuilderStore.getState().draft.display.style.title).toBe('Receita do mês');
  });

  it('keeps formatting visible and reveals advanced options on demand without resetting them', async () => {
    useBuilderStore.getState().setLimit(75);
    render(<PreferencesPanel />);
    expect(screen.getByText('Formato')).toBeVisible();
    expect(screen.getByLabelText('Limite de linhas')).not.toBeVisible();
    const user = userEvent.setup();
    await user.click(screen.getByText('Mais opções de visualização'));
    expect(screen.getByLabelText('Limite de linhas')).toHaveValue(75);
    await user.clear(screen.getByLabelText('Limite de linhas'));
    await user.type(screen.getByLabelText('Limite de linhas'), '50');
    await user.click(screen.getByText('Mais opções de visualização'));
    expect(useBuilderStore.getState().draft.limit).toBe(50);
  });
});
