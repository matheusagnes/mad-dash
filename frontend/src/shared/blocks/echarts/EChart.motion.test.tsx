import { act, render } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { LineBlock } from '../types';
import { EChart } from './EChart';

const chart = vi.hoisted(() => ({
  setOption: vi.fn(),
  on: vi.fn(),
  resize: vi.fn(),
  dispose: vi.fn(),
  getDataURL: vi.fn(),
}));
const init = vi.hoisted(() => vi.fn());
vi.mock('./core', () => ({
  echarts: {
    init: (...args: unknown[]) => {
      init(...args);
      return chart;
    },
  },
}));

const block: LineBlock = {
  type: 'line',
  xLabels: ['Jan', 'Feb'],
  series: [{ name: 'Sales', color: '#123456', points: [1, 2] }],
};

afterEach(() => {
  vi.unstubAllGlobals();
  vi.clearAllMocks();
});

describe('chart motion preference', () => {
  it('disables initial and update animation and responds live without losing the chart instance', () => {
    vi.stubGlobal(
      'ResizeObserver',
      class {
        observe() {}
        disconnect() {}
      },
    );
    let reduced = true;
    const listeners = new Set<() => void>();
    vi.stubGlobal('matchMedia', () => ({
      get matches() {
        return reduced;
      },
      addEventListener: (_: string, listener: () => void) => listeners.add(listener),
      removeEventListener: (_: string, listener: () => void) => listeners.delete(listener),
    }));
    const { rerender, unmount } = render(<EChart block={block} />);
    expect(chart.setOption.mock.lastCall?.[0]).toMatchObject({
      animation: false,
      animationDuration: 0,
      animationDurationUpdate: 0,
      tooltip: { transitionDuration: 0 },
    });
    const updated: LineBlock = { ...block, series: [{ ...block.series[0], points: [3, 4] }] };
    rerender(<EChart block={updated} />);
    expect(chart.setOption.mock.lastCall?.[0]).toMatchObject({
      animation: false,
      series: [{ data: [3, 4] }],
    });
    act(() => {
      reduced = false;
      listeners.forEach((listener) => listener());
    });
    expect(chart.setOption.mock.lastCall?.[0].animation).not.toBe(false);
    expect(chart.setOption.mock.lastCall?.[0].animationDuration).toBe(380);
    act(() => {
      reduced = true;
      listeners.forEach((listener) => listener());
    });
    expect(chart.setOption.mock.lastCall?.[0].animation).toBe(false);
    expect(init).toHaveBeenCalledTimes(1);
    unmount();
    expect(listeners.size).toBe(0);
    expect(chart.dispose).toHaveBeenCalledTimes(1);
  });
});
