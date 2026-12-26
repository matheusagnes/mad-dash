import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import '@/app/i18n';
import { dashboardsApi } from '../api';
import { useEditorStore } from '../editor-store';
import type { LayoutItem } from '../types';
import { CardWidgetsDialog } from './CardWidgetsDialog';
import { keptScenarios } from './ScenarioEditor';

const item: LayoutItem = { widget: 'a', x: 0, y: 0, w: 6, h: 4, with: [{ widget: 'b' }] };
const named = (ulid: string) => ({ ulid, name: `Analysis ${ulid}`, kind: 'sql' });

beforeEach(() => {
  vi.restoreAllMocks();
  vi.spyOn(dashboardsApi, 'widgets').mockImplementation(
    async ({ dashboard } = {}) => (dashboard ? [] : ['a', 'b', 'c', 'd'].map(named)) as never,
  );
});

describe('the analyses of a card', () => {
  it('leave and come, and none is twice in the dashboard', async () => {
    const onSave = vi.fn();
    const user = userEvent.setup();
    render(
      <QueryClientProvider
        client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
      >
        <CardWidgetsDialog
          dashUlid="x"
          item={item}
          used={['a', 'b', 'd']}
          onSave={onSave}
          onClose={vi.fn()}
        />
      </QueryClientProvider>,
    );
    await user.click(
      await screen.findByRole('button', { name: /^(Tirar|Remove|Quitar) Analysis b$/ }),
    );
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Analysis c' })).toBeInTheDocument(),
    );
    expect(screen.queryByRole('button', { name: 'Analysis d' })).toBeNull();
    await user.click(screen.getByRole('button', { name: 'Analysis c' }));
    await user.click(screen.getByRole('button', { name: /^(Salvar|Save|Guardar)$/ }));
    expect(onSave).toHaveBeenCalledWith([{ widget: 'c' }]);
  });
});

describe('the draft', () => {
  it('keeps the others of a card, and has no key when there are none', () => {
    const store = useEditorStore.getState();
    store.enterEdit('x', { tabs: [], items: [item] });
    store.setCardWidgets('a', [{ widget: 'c' }]);
    expect(useEditorStore.getState().draftLayout).toMatchObject([{ with: [{ widget: 'c' }] }]);
    store.setCardWidgets('a', []);
    expect(useEditorStore.getState().draftLayout?.[0]).not.toHaveProperty('with');
    store.exitEdit();
  });
});

describe('scenarios', () => {
  it('without a name or a value are not kept, nor values of filters that are gone', () => {
    const defs = [{ key: 'uf', label: 'UF', type: 'text' as const }];
    expect(
      keptScenarios(
        [
          { id: '1', name: ' Good ', values: { uf: 'SP', gone: '1' } },
          { id: '2', name: '', values: { uf: 'SP' } },
          { id: '3', name: 'Empty', values: { gone: '1' } },
        ],
        defs,
      ),
    ).toEqual([{ id: '1', name: 'Good', values: { uf: 'SP' } }]);
  });
});
