import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeAll, beforeEach, describe, expect, it } from 'vitest';
import i18n from '@/app/i18n';
import ptBR from '@/app/i18n/pt-BR.json';
import { useBuilderStore } from '../builder-store';
import { BLOCK_TYPES, type ResultColumn } from '../types';
import { VIZ_REGISTRY } from '../viz-registry';
import { VizTypeSwitcher } from './VizTypeSwitcher';

const columns: ResultColumn[] = [
  { name: 'country', type: 'string' },
  { name: 'total', type: 'number' },
  { name: 'margin', type: 'number' },
];

const dateColumns: ResultColumn[] = [
  { name: 'month', type: 'date' },
  { name: 'total', type: 'number' },
];

beforeAll(async () => {
  // Radix tooltips position via floating-ui, which observes resize.
  class ResizeObserverStub {
    observe() {}
    unobserve() {}
    disconnect() {}
  }
  globalThis.ResizeObserver ??= ResizeObserverStub as unknown as typeof ResizeObserver;
  await i18n.changeLanguage('pt-BR');
});

beforeEach(() => {
  useBuilderStore.getState().init({ kind: 'sql', dataSourceUlid: 'ds_1' });
});

describe('VizTypeSwitcher', () => {
  it('always renders every supported type', () => {
    render(<VizTypeSwitcher columns={columns} />);
    // Derived from the registry so a new type can never be silently missing
    // from the picker; BLOCK_TYPES mirrors BlockBuilder::TYPES.
    expect(VIZ_REGISTRY.map((v) => v.id).sort()).toEqual([...BLOCK_TYPES].sort());
    for (const viz of VIZ_REGISTRY) {
      expect(document.querySelector(`[data-viz="${viz.id}"]`)).toBeInTheDocument();
    }
  });

  it('offers the new chart types in the picker', () => {
    render(<VizTypeSwitcher columns={columns} />);
    for (const id of ['scatter', 'combo', 'trend']) {
      expect(document.querySelector(`[data-viz="${id}"]`)).toBeInTheDocument();
    }
  });

  it('dims incompatible types (aria-disabled + 35% opacity)', () => {
    // Empty mapping: bar needs a dimension AND a metric.
    render(<VizTypeSwitcher columns={columns} />);
    const bar = screen.getByRole('radio', { name: ptBR.builder.viz.bar });
    expect(bar).toHaveAttribute('aria-disabled', 'true');
    expect(bar.className).toContain('opacity-35');

    const table = screen.getByRole('radio', { name: ptBR.builder.viz.table });
    expect(table).toHaveAttribute('aria-disabled', 'false');
  });

  it('shows the reason in a tooltip on an incompatible type', async () => {
    const user = userEvent.setup();
    render(<VizTypeSwitcher columns={columns} />);
    const bar = screen.getByRole('radio', { name: ptBR.builder.viz.bar });

    await user.hover(bar);
    const reason = ptBR.builder.viz.reasons.needDimension;
    expect(await screen.findAllByText(reason)).not.toHaveLength(0);
  });

  it('clicking an incompatible type does nothing', async () => {
    const user = userEvent.setup();
    render(<VizTypeSwitcher columns={columns} />);
    await user.click(screen.getByRole('radio', { name: ptBR.builder.viz.bar }));
    expect(useBuilderStore.getState().draft.display.type).toBe('table');
    expect(useBuilderStore.getState().draft.typeLocked).toBe(false);
  });

  it('clicking a compatible type selects it and locks against suggestions', async () => {
    const user = userEvent.setup();
    useBuilderStore.getState().addColumn('dimension', 'country');
    useBuilderStore.getState().addColumn('metric', 'total');
    render(<VizTypeSwitcher columns={columns} />);

    await user.click(screen.getByRole('radio', { name: ptBR.builder.viz.donut }));
    const state = useBuilderStore.getState();
    expect(state.draft.display.type).toBe('donut');
    expect(state.draft.typeLocked).toBe(true);
  });

  it('marks the suggested type with ✦ while the type is unlocked', () => {
    useBuilderStore.getState().addColumn('dimension', 'country');
    useBuilderStore.getState().addColumn('metric', 'total');
    render(<VizTypeSwitcher columns={columns} />);
    // Signature (string dim + 1 metric) suggests bar; current type is table.
    const bar = document.querySelector('[data-viz="bar"]');
    expect(bar?.querySelector('[data-suggested]')).toBeTruthy();
  });

  it('hides the suggestion once the type is locked', () => {
    const state = useBuilderStore.getState();
    state.addColumn('dimension', 'country');
    state.addColumn('metric', 'total');
    state.setDisplayType('donut');
    render(<VizTypeSwitcher columns={columns} />);
    expect(document.querySelector('[data-suggested]')).toBeNull();
  });

  describe('new chart types', () => {
    it('dims scatter and combo until a SECOND metric is mapped', () => {
      const state = useBuilderStore.getState();
      state.addColumn('dimension', 'country');
      state.addColumn('metric', 'total');
      render(<VizTypeSwitcher columns={columns} />);

      expect(document.querySelector('[data-viz="scatter"]')).toHaveAttribute('aria-disabled', 'true');
      expect(document.querySelector('[data-viz="combo"]')).toHaveAttribute('aria-disabled', 'true');
    });

    it('enables scatter and combo with two metrics', () => {
      const state = useBuilderStore.getState();
      state.addColumn('dimension', 'country');
      state.addColumn('metric', 'total');
      state.addColumn('metric', 'margin');
      render(<VizTypeSwitcher columns={columns} />);

      expect(document.querySelector('[data-viz="scatter"]')).toHaveAttribute('aria-disabled', 'false');
      expect(document.querySelector('[data-viz="combo"]')).toHaveAttribute('aria-disabled', 'false');
    });

    it('explains the two-metric requirement in the tooltip', async () => {
      const user = userEvent.setup();
      const state = useBuilderStore.getState();
      state.addColumn('dimension', 'country');
      state.addColumn('metric', 'total');
      render(<VizTypeSwitcher columns={columns} />);

      await user.hover(screen.getByRole('radio', { name: ptBR.builder.viz.combo }));
      expect(
        await screen.findAllByText(ptBR.builder.viz.reasons.needTwoMetrics),
      ).not.toHaveLength(0);
    });

    it('dims trend on a non-temporal dimension and enables it on a date one', () => {
      const state = useBuilderStore.getState();
      state.addColumn('dimension', 'country');
      state.addColumn('metric', 'total');
      const { unmount } = render(<VizTypeSwitcher columns={columns} />);
      expect(document.querySelector('[data-viz="trend"]')).toHaveAttribute('aria-disabled', 'true');
      unmount();

      useBuilderStore.getState().init({ kind: 'sql', dataSourceUlid: 'ds_1' });
      const next = useBuilderStore.getState();
      next.addColumn('dimension', 'month');
      next.addColumn('metric', 'total');
      render(<VizTypeSwitcher columns={dateColumns} />);
      expect(document.querySelector('[data-viz="trend"]')).toHaveAttribute('aria-disabled', 'false');
    });

    it('selects a new type on click like any other', async () => {
      const user = userEvent.setup();
      const state = useBuilderStore.getState();
      state.addColumn('dimension', 'country');
      state.addColumn('metric', 'total');
      state.addColumn('metric', 'margin');
      render(<VizTypeSwitcher columns={columns} />);

      await user.click(screen.getByRole('radio', { name: ptBR.builder.viz.scatter }));
      expect(useBuilderStore.getState().draft.display.type).toBe('scatter');
    });
  });
});
