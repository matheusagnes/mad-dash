// Chart → PNG snapshot + browser download. Dependency-free, studio-only
// (the embed deliberately skips PNG to keep its bundle lean — nothing in
// src/embed imports this module).
//
// How it reaches the chart: shared/blocks must never import from @/features,
// and threading a ref through BlockRenderer → ChartBlock → EChart would leak
// studio concerns into every renderer. Instead EChart registers a snapshot
// function on its own DOM node (CHART_EXPORT_PROP) and this module reads it
// back off the rendered subtree.
//
// The charts use the SVG renderer, so the snapshot is an SVG data URL — it is
// rasterized here through an offscreen canvas at `pixelRatio`. That is safe
// because every color reaching ECharts is already a COMPUTED value (see
// echarts/theme.ts resolveColor): the SVG carries no CSS custom property and
// therefore renders identically detached from the document.

import {
  CHART_EXPORT_PROP,
  CHART_EXPORT_SELECTOR as CHART_NODE,
  type ChartExportHost,
} from '../blocks/chart-export-handle';

/** Whether `root` contains a chart that can produce a PNG right now. */
export function hasChartSnapshot(root: HTMLElement | null | undefined): boolean {
  return snapshotFn(root) !== null;
}

function snapshotFn(root: HTMLElement | null | undefined): (() => string) | null {
  if (!root) return null;
  const node = (
    root.matches?.(CHART_NODE) ? root : root.querySelector(CHART_NODE)
  ) as ChartExportHost | null;
  const fn = node?.[CHART_EXPORT_PROP];
  return typeof fn === 'function' ? fn : null;
}

/** Rasterize any image data URL (SVG or PNG) onto an opaque canvas. */
async function rasterize(
  dataUrl: string,
  width: number,
  height: number,
  pixelRatio: number,
  backgroundColor: string,
  caption = '',
): Promise<string> {
  const img = new Image();
  img.decoding = 'sync';
  await new Promise<void>((resolve, reject) => {
    img.onload = () => resolve();
    img.onerror = () => reject(new Error('chart snapshot could not be decoded'));
    img.src = dataUrl;
  });

  // The SVG carries no intrinsic size in some browsers — fall back to the
  // measured element box so the export is never 0×0.
  const w = Math.max(1, Math.round((img.naturalWidth || width) * pixelRatio));
  const h = Math.max(1, Math.round((img.naturalHeight || height) * pixelRatio));

  const canvas = document.createElement('canvas');
  canvas.width = w;
  canvas.height = h;
  const ctx = canvas.getContext('2d');
  if (!ctx) throw new Error('canvas 2d context unavailable');
  // Period goals carry their dates and denominator into the image. Wrap the
  // visible caption rather than losing the reporting period when it is shared.
  const font = `${12 * pixelRatio}px sans-serif`;
  ctx.font = font;
  const lines: string[] = [];
  for (const paragraph of caption.split('\n').filter(Boolean)) {
    let line = '';
    for (const word of paragraph.split(/\s+/)) {
      const next = line ? `${line} ${word}` : word;
      if (line && ctx.measureText(next).width > w - 24 * pixelRatio) {
        lines.push(line);
        line = word;
      } else line = next;
    }
    if (line) lines.push(line);
  }
  const lineHeight = 18 * pixelRatio;
  const captionHeight = lines.length ? lines.length * lineHeight + 16 * pixelRatio : 0;
  canvas.height = h + captionHeight;
  // Charts are drawn on transparency; a PNG pasted into a doc needs a ground.
  ctx.fillStyle = backgroundColor;
  ctx.fillRect(0, 0, w, canvas.height);
  ctx.drawImage(img, 0, captionHeight, w, h);
  ctx.font = font;
  ctx.fillStyle = '#1f2937';
  ctx.textBaseline = 'top';
  lines.forEach((line, index) =>
    ctx.fillText(line, 12 * pixelRatio, 8 * pixelRatio + index * lineHeight),
  );
  return canvas.toDataURL('image/png');
}

export interface ChartPngOptions {
  /** Device-pixel multiplier for a crisp export (default 2). */
  pixelRatio?: number;
  /** Opaque background painted under the chart (default white). */
  backgroundColor?: string;
}

/**
 * PNG data URL for the chart inside `root`, or null when there is none
 * (table/pivot/kpi/trend blocks — the caller should hide the action instead).
 */
export async function chartToPng(
  root: HTMLElement | null | undefined,
  { pixelRatio = 2, backgroundColor = '#ffffff' }: ChartPngOptions = {},
): Promise<string | null> {
  const snapshot = snapshotFn(root);
  if (!snapshot) return null;
  const node = (
    root!.matches?.(CHART_NODE) ? root! : root!.querySelector(CHART_NODE)
  ) as HTMLElement;
  const rect = node.getBoundingClientRect();
  const caption =
    node.closest('.block-chart')?.querySelector<HTMLElement>('.block-goal-context')?.innerText ??
    '';
  return rasterize(
    snapshot(),
    rect.width || 640,
    rect.height || 320,
    pixelRatio,
    backgroundColor,
    caption,
  );
}

/** Trigger the .png download in the browser. */
export function downloadDataUrl(filename: string, dataUrl: string): void {
  const a = document.createElement('a');
  a.href = dataUrl;
  a.download = filename.endsWith('.png') ? filename : `${filename}.png`;
  document.body.appendChild(a);
  a.click();
  a.remove();
}

/** Snapshot + download in one call; resolves false when there was no chart. */
export async function downloadChartPng(
  root: HTMLElement | null | undefined,
  filename: string,
  options?: ChartPngOptions,
): Promise<boolean> {
  const dataUrl = await chartToPng(root, options);
  if (!dataUrl) return false;
  downloadDataUrl(filename, dataUrl);
  return true;
}
