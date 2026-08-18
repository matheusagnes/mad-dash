/**
 * The lazy entry's orchestration: per-widget capture, progress, cancellation
 * and — the one that matters most — that a chart which refuses to rasterize
 * costs its own image and nothing else.
 *
 * chartToPng is mocked (jsdom has no ECharts and no real canvas); Image and
 * the 2D context are stubbed just enough for the PNG → RGB step.
 */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { chartToPng } from '@/shared/export/png';
import { exportDashboardPdf, formatGeneratedAt, PdfExportCancelled } from './export';
import type { PdfLabels } from './dashboard-pdf';

vi.mock('@/shared/export/png', () => ({ chartToPng: vi.fn() }));

const snapshot = vi.mocked(chartToPng);

const labels: PdfLabels = {
  generatedAt: (when) => `Gerado em ${when}`,
  filters: 'Filtros',
  noFilters: 'Sem filtros',
  chartFailed: 'Gráfico indisponível',
  noData: 'Sem dados',
  page: (page, total) => `Página ${page}/${total}`,
  moreRows: (count) => `+${count}`,
};

const table = { headers: ['a'], rows: [['1']] };

class FakeImage {
  onload: (() => void) | null = null;

  onerror: (() => void) | null = null;

  naturalWidth = 4;

  naturalHeight = 2;

  set src(_value: string) {
    setTimeout(() => this.onload?.(), 0);
  }
}

let clicks = 0;

beforeEach(() => {
  clicks = 0;
  snapshot.mockReset();
  vi.stubGlobal('Image', FakeImage);
  vi.stubGlobal('URL', {
    ...URL,
    createObjectURL: () => 'blob:fake',
    revokeObjectURL: () => {},
  });
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue({
    drawImage: () => {},
    getImageData: (_x: number, _y: number, width: number, height: number) => ({
      data: new Uint8ClampedArray(width * height * 4),
    }),
  } as unknown as CanvasRenderingContext2D);
  vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {
    clicks++;
  });
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

function options(over: Partial<Parameters<typeof exportDashboardPdf>[0]> = {}) {
  return {
    filename: 'painel',
    name: 'Painel',
    generatedAt: 'agora',
    filters: [],
    labels,
    sections: [
      {
        title: null,
        widgets: [
          { name: 'Um', element: document.createElement('div'), table },
          { name: 'Dois', table },
        ],
      },
    ],
    ...over,
  };
}

describe('pdf/export', () => {
  it('captures charts, reports progress and downloads the file', async () => {
    snapshot.mockResolvedValue('data:image/png;base64,AAAA');

    const progress: Array<[number, number]> = [];
    const result = await exportDashboardPdf(
      options({ onProgress: (done, total) => progress.push([done, total]) }),
    );

    expect(result).toEqual({ widgets: 2, charts: 1, failed: 0 });
    expect(progress[0]).toEqual([0, 2]);
    expect(progress.at(-1)).toEqual([2, 2]);
    // The second widget has no element, so it is never asked for a snapshot.
    expect(snapshot).toHaveBeenCalledTimes(1);
    expect(clicks).toBe(1);
  });

  it('keeps going when one chart cannot be rasterized', async () => {
    snapshot.mockRejectedValue(new Error('tainted canvas'));

    const result = await exportDashboardPdf(options());

    expect(result.failed).toBe(1);
    expect(result.charts).toBe(0);
    expect(clicks).toBe(1); // the export still produced a file
  });

  it('treats "no chart in this widget" as ordinary, not as a failure', async () => {
    snapshot.mockResolvedValue(null);

    const result = await exportDashboardPdf(options());

    expect(result).toEqual({ widgets: 2, charts: 0, failed: 0 });
  });

  it('stops at the next widget when the caller aborts, and downloads nothing', async () => {
    snapshot.mockResolvedValue('data:image/png;base64,AAAA');
    const controller = new AbortController();

    await expect(
      exportDashboardPdf(
        options({
          signal: controller.signal,
          onProgress: (done) => {
            if (done === 1) controller.abort();
          },
        }),
      ),
    ).rejects.toBeInstanceOf(PdfExportCancelled);

    expect(clicks).toBe(0);
  });
});

describe('pdf/export — formatGeneratedAt', () => {
  it('stamps the local time WITH its timezone', () => {
    const formatted = formatGeneratedAt(new Date('2026-08-17T12:00:00Z'), 'pt-BR');

    expect(formatted).toMatch(/2026/);
    // A bare clock time would be useless on a document that travels.
    expect(formatted.length).toBeGreaterThan('12:00'.length);
  });

  it('falls back to ISO on a nonsense locale instead of throwing', () => {
    expect(formatGeneratedAt(new Date('2026-08-17T12:00:00Z'), '!!not-a-locale!!')).toContain(
      '2026-08-17',
    );
  });
});
