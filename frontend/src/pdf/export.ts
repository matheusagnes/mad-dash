// The lazy entry point of the PDF feature: everything above this line in the
// import graph is downloaded ONLY when someone actually clicks "Exportar PDF"
// (`await import('@/pdf/export')` from the studio view page and the public
// page). Nothing in src/shared, src/embed or any eagerly-loaded module may
// import this file, or the whole writer lands in every bundle.
//
// It owns the three things the pure composer cannot: reaching into the DOM for
// chart snapshots, reporting progress to a UI that is still interactive, and
// handing the finished bytes to the browser.
//
// Rasterization is per widget and failure is per widget: a chart that refuses
// to snapshot (a renderer that never mounted, a tainted canvas) costs its own
// image and nothing else — the widget falls back to its table, or to a visible
// placeholder, and the export finishes. An export that throws away twenty good
// pages because of one bad chart would be strictly worse than no feature.

import { chartToPng } from '@/shared/export/png';
import {
  buildDashboardPdf,
  type DashboardPdfInput,
  type PdfFilterValue,
  type PdfLabels,
  type PdfTable,
  type PdfWidget,
} from './dashboard-pdf';
import type { PdfImageData } from './writer';

export type { PdfFilterValue, PdfLabels, PdfTable } from './dashboard-pdf';

/** Thrown when the caller's AbortSignal fires mid-export. */
export class PdfExportCancelled extends Error {
  constructor() {
    super('PDF export cancelled');
    this.name = 'PdfExportCancelled';
  }
}

export interface PdfWidgetSource {
  name: string;
  /**
   * Subtree that may hold a chart. Null/absent for a widget that is not
   * mounted right now (another tab) — it exports as a table.
   */
  element?: HTMLElement | null;
  table: PdfTable | null;
}

export interface PdfSectionSource {
  title: string | null;
  widgets: PdfWidgetSource[];
}

export interface ExportDashboardPdfOptions {
  /** Without the .pdf suffix — it is appended when missing. */
  filename: string;
  name: string;
  /** Already formatted in the reader's locale AND timezone. */
  generatedAt: string;
  filters: PdfFilterValue[];
  sections: PdfSectionSource[];
  labels: PdfLabels;
  /** Ground painted under a transparent chart (default white). */
  backgroundColor?: string;
  onProgress?: (done: number, total: number) => void;
  signal?: AbortSignal;
}

export interface PdfExportResult {
  widgets: number;
  charts: number;
  /** Charts that were present but could not be rasterized. */
  failed: number;
}

/**
 * Charts print at 1.5× the on-screen size: enough that lines and labels stay
 * crisp on paper, far enough from 3× that a twelve-widget dashboard does not
 * produce a 40MB file.
 */
const PIXEL_RATIO = 1.5;

export async function exportDashboardPdf(
  options: ExportDashboardPdfOptions,
): Promise<PdfExportResult> {
  const { sections, signal, onProgress } = options;
  const total = sections.reduce((sum, section) => sum + section.widgets.length, 0);

  let done = 0;
  let charts = 0;
  let failed = 0;

  onProgress?.(0, total);

  const built: DashboardPdfInput['sections'] = [];

  for (const section of sections) {
    const widgets: PdfWidget[] = [];

    for (const source of section.widgets) {
      if (signal?.aborted === true) throw new PdfExportCancelled();

      // One turn of the event loop per widget: the progress indicator has to
      // actually paint, and a 12-widget export otherwise blocks the UI thread
      // from the click until the download.
      await Promise.resolve();

      const widget = await captureWidget(source, options.backgroundColor);
      if (widget.image) charts++;
      if (widget.chartFailed === true) failed++;
      widgets.push(widget);

      done++;
      onProgress?.(done, total);
    }

    built.push({ title: section.title, widgets });
  }

  if (signal?.aborted === true) throw new PdfExportCancelled();

  const bytes = buildDashboardPdf({
    name: options.name,
    generatedAt: options.generatedAt,
    filters: options.filters,
    sections: built,
    labels: options.labels,
  });

  downloadPdf(options.filename, bytes);

  return { widgets: total, charts, failed };
}

/**
 * The generation timestamp, in the READER's locale and timezone, with the zone
 * spelled out. "14:32" alone is worthless on a document that travels: the
 * whole point of stamping an export is that whoever opens it next can tell
 * when these numbers were true, and from where.
 */
export function formatGeneratedAt(date: Date, locale: string): string {
  try {
    return new Intl.DateTimeFormat(locale, {
      dateStyle: 'medium',
      timeStyle: 'short',
      timeZoneName: 'short',
    }).format(date);
  } catch {
    return date.toISOString();
  }
}

async function captureWidget(
  source: PdfWidgetSource,
  backgroundColor?: string,
): Promise<PdfWidget> {
  const table = source.table ?? null;

  if (!source.element) return { name: source.name, table };

  try {
    const dataUrl = await chartToPng(source.element, {
      pixelRatio: PIXEL_RATIO,
      ...(backgroundColor === undefined ? {} : { backgroundColor }),
    });
    // null = this widget simply has no chart (a table, a KPI strip) — not a
    // failure, and nothing to report to the user.
    if (dataUrl === null) return { name: source.name, table };

    return { name: source.name, image: await decodeImage(dataUrl), table };
  } catch {
    return { name: source.name, chartFailed: true, table };
  }
}

/**
 * PNG data URL → raw RGB samples. PDF has no PNG container: an image is raw
 * samples plus a filter, so the picture goes through a canvas to come back out
 * as bytes the writer can Flate-compress. Alpha is dropped — chartToPng
 * already paints an opaque ground under the chart.
 */
async function decodeImage(dataUrl: string): Promise<PdfImageData> {
  const image = new Image();
  await new Promise<void>((resolve, reject) => {
    image.onload = () => resolve();
    image.onerror = () => reject(new Error('chart snapshot could not be decoded'));
    image.src = dataUrl;
  });

  const width = Math.max(1, image.naturalWidth || image.width);
  const height = Math.max(1, image.naturalHeight || image.height);

  const canvas = document.createElement('canvas');
  canvas.width = width;
  canvas.height = height;
  const context = canvas.getContext('2d');
  if (!context) throw new Error('canvas 2d context unavailable');
  context.drawImage(image, 0, 0, width, height);

  const { data } = context.getImageData(0, 0, width, height);
  const rgb = new Uint8Array(width * height * 3);
  for (let source = 0, target = 0; source < data.length; source += 4) {
    rgb[target++] = data[source];
    rgb[target++] = data[source + 1];
    rgb[target++] = data[source + 2];
  }

  return { rgb, width, height };
}

function downloadPdf(filename: string, bytes: Uint8Array): void {
  const buffer = new ArrayBuffer(bytes.byteLength);
  new Uint8Array(buffer).set(bytes);
  const blob = new Blob([buffer], { type: 'application/pdf' });
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement('a');
  anchor.href = url;
  anchor.download = filename.endsWith('.pdf') ? filename : `${filename}.pdf`;
  document.body.appendChild(anchor);
  anchor.click();
  anchor.remove();
  setTimeout(() => URL.revokeObjectURL(url), 4000);
}
