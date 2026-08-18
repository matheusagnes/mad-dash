// Event markers as they RENDER — in both skins.
//
// The studio and the embed/public page share these components and differ only
// in CSS (styles/blocks-studio.css scopes everything under `.md-blocks`,
// embed/embed.css does not), so what is pinned here is the semantic class
// vocabulary both stylesheets target, plus the interaction that opens the card
// in each of them.

import { act, fireEvent, render, screen } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { BlockRenderer } from './BlockRenderer';
import { setBlockLocale } from './format';
import type { BlockEvent, LineBlock, TrendBlock } from './types';

/** Captured ECharts handlers, so a markLine hover can be simulated. */
const handlers: Record<string, (params: unknown) => void> = {};

vi.mock('./echarts/core', () => ({
  echarts: {
    init: () => ({
      setOption: vi.fn(),
      resize: vi.fn(),
      dispose: vi.fn(),
      getDataURL: () => 'data:image/svg+xml,',
      on: (name: string, handler: (params: unknown) => void) => {
        handlers[name] = handler;
      },
    }),
  },
}));

class StubResizeObserver {
  observe() {}
  disconnect() {}
}

const EVENT: BlockEvent = {
  id: '01hq',
  x: 1,
  title: 'v4.2 no ar',
  description: 'Checkout novo',
  date: '2026-08-14T00:00:00',
  color: 'var(--c-2)',
  timeline: 'Releases',
};

const lineBlock: LineBlock = {
  type: 'line',
  xLabels: ['2026-08-13', '2026-08-14', '2026-08-15'],
  series: [{ name: 'Receita', color: 'var(--c-1)', points: [1, 2, 3] }],
  events: [EVENT],
};

const trendBlock: TrendBlock = {
  type: 'trend',
  value: 3,
  points: [1, 2, 3],
  xLabels: ['2026-08-13', '2026-08-14', '2026-08-15'],
  events: [EVENT],
};

/** The two skins: the studio scopes its CSS under `.md-blocks`. */
const SKINS: Array<{ name: string; wrapper: string | undefined }> = [
  { name: 'studio', wrapper: 'md-blocks' },
  { name: 'embed', wrapper: undefined },
];

beforeEach(() => {
  for (const key of Object.keys(handlers)) delete handlers[key];
  globalThis.ResizeObserver = StubResizeObserver as unknown as typeof ResizeObserver;
  setBlockLocale('pt-BR');
});

describe.each(SKINS)('event markers — $name skin', ({ wrapper }) => {
  const draw = (children: React.ReactNode) =>
    render(<div className={wrapper}>{children}</div>);

  it('opens the card from a markLine hover on a chart block', () => {
    draw(<BlockRenderer block={lineBlock} />);

    // No card until a marker is hovered — it is not a permanent legend.
    expect(document.querySelector('.blk-evt-card')).toBeNull();

    // ECharts fires from outside React, so the state update needs an act().
    act(() =>
      handlers.mouseover?.({
        componentType: 'markLine',
        data: { mi: 0 },
        event: { offsetX: 40, offsetY: 20 },
      }),
    );

    const card = document.querySelector('.blk-evt-card');
    expect(card).not.toBeNull();
    expect(screen.getByText('v4.2 no ar')).toBeInTheDocument();
    expect(screen.getByText('Checkout novo')).toBeInTheDocument();
    // The timeline name captions the date, so a marker says WHOSE it is.
    expect(card?.textContent).toContain('Releases');
    // The colour rides on the dot, in the token form dark mode follows.
    expect(document.querySelector('.blk-evt-dot')?.getAttribute('style')).toContain('var(--c-2)');
  });

  it('closes the card on pointer-leave', () => {
    draw(<BlockRenderer block={lineBlock} />);
    act(() => handlers.mouseover?.({ componentType: 'markLine', data: { mi: 0 }, event: {} }));

    fireEvent.mouseLeave(document.querySelector('.blk-evt-card')!);
    expect(document.querySelector('.blk-evt-card')).toBeNull();
  });

  it('ignores a click that is not on a marker (drill-down keeps working)', () => {
    const onDataClick = vi.fn();
    draw(<BlockRenderer block={lineBlock} onDataClick={onDataClick} />);

    act(() => handlers.click?.({ componentType: 'series', dataIndex: 2 }));

    expect(onDataClick).toHaveBeenCalledTimes(1);
    expect(document.querySelector('.blk-evt-card')).toBeNull();
  });

  it('opens the card by TAP on a marker — phones have no hover', () => {
    draw(<BlockRenderer block={lineBlock} />);
    act(() => handlers.click?.({ componentType: 'markLine', data: { mi: 0 }, event: {} }));
    expect(screen.getByText('v4.2 no ar')).toBeInTheDocument();
  });

  it('draws a tick over a trend sparkline and opens the same card', () => {
    draw(<BlockRenderer block={trendBlock} />);

    const tick = document.querySelector('.trend-evt');
    expect(tick).not.toBeNull();
    expect(document.querySelector('.trend-evt-line')?.getAttribute('stroke')).toBe('var(--c-2)');

    fireEvent.click(tick!);
    expect(screen.getByText('v4.2 no ar')).toBeInTheDocument();
  });

  it('leaves a block with no events untouched', () => {
    const bare: TrendBlock = { ...trendBlock };
    delete bare.events;
    draw(<BlockRenderer block={bare} />);

    expect(document.querySelector('.trend-evt')).toBeNull();
    expect(document.querySelector('.blk-evt-card')).toBeNull();
  });
});

describe('event card content', () => {
  it('renders an all-day event without an invented time', () => {
    render(<BlockRenderer block={trendBlock} />);
    fireEvent.click(document.querySelector('.trend-evt')!);

    const meta = document.querySelector('.blk-evt-meta')!.textContent ?? '';
    expect(meta).not.toContain(':');
  });

  it('renders the time when the author gave one', () => {
    const timed: TrendBlock = {
      ...trendBlock,
      events: [{ ...EVENT, date: '2026-08-14T09:30:00', allDay: false }],
    };
    render(<BlockRenderer block={timed} />);
    fireEvent.click(document.querySelector('.trend-evt')!);

    expect(document.querySelector('.blk-evt-meta')!.textContent).toContain('09:30');
  });
});
