// The modular ECharts build actually DRAWS what the option builder emits.
//
// Every other chart test either asserts on the option object or mocks
// `./core` away, which is exactly the blind spot this file covers: in a
// tree-shaken `echarts/core` build an unregistered component is dropped in
// SILENCE. A `markLine` reaches setOption, no warning is logged, and the
// timeline event markers simply never appear — in the studio, in the embed, in
// the public page and in the PNG/PDF exports at once.
//
// So this renders for real (SVG renderer, explicit size — jsdom measures
// nothing) and reads the emitted markup back.
//
// `.tsx` on purpose: vitest.config.ts routes .test.ts to node and .test.tsx to
// jsdom, and echarts.init needs a DOM node.

import { describe, expect, it } from 'vitest';
import { collapseEventMarkers } from '../annotations';
import type { LineBlock } from '../types';
import { echarts } from './core';
import { blockToOption } from './options';

const block: LineBlock = {
  type: 'line',
  xLabels: ['2026-08-12', '2026-08-13', '2026-08-14', '2026-08-15'],
  series: [{ name: 'Receita', color: '#2563eb', points: [1, 2, 3, 4] }],
  events: [
    { id: 'e1', x: 1, title: 'v4.2', date: '2026-08-13T00:00:00', color: '#2563eb' },
    { id: 'e2', x: 3, title: 'campanha', date: '2026-08-15T00:00:00', color: '#16a34a' },
  ],
};

function renderSvg(markers: ReturnType<typeof collapseEventMarkers>): string {
  const host = document.createElement('div');
  document.body.appendChild(host);
  const chart = echarts.init(host, undefined, { renderer: 'svg', width: 640, height: 320 });
  chart.setOption(blockToOption(block, markers));
  const svg = (chart as unknown as { renderToSVGString: () => string }).renderToSVGString();
  chart.dispose();
  host.remove();

  return svg;
}

describe('the registered ECharts build', () => {
  it('draws the event markers the option builder asks for', () => {
    const svg = renderSvg(collapseEventMarkers(block.events!, 12));

    // The marker labels — the visible half of a marker.
    expect(svg).toContain('v4.2');
    expect(svg).toContain('campanha');
    // …and the dashed rule itself, which only MarkLineComponent can emit.
    expect(svg).toMatch(/stroke-dasharray/);
  });

  it('draws no marker rule when the block carries none', () => {
    const svg = renderSvg([]);

    expect(svg).not.toContain('v4.2');
    expect(svg).not.toMatch(/stroke-dasharray/);
  });
});
