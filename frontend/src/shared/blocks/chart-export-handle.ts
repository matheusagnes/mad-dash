// The contract between a rendered chart and whoever wants a PNG of it.
//
// Deliberately a standalone, dependency-free module: EChart.tsx (which pulls
// the whole ECharts core) registers the handle, and shared/export/png.ts reads
// it back WITHOUT importing that graph — so a bundle that only exports never
// drags a charting library in.
//
// Why a DOM property rather than a prop or a context: shared/blocks must never
// import from @/features (scripts/check-shared-css.mjs enforces it), and
// threading a ref through BlockRenderer → ChartBlock → EChart would put a
// studio-only concern into every renderer's signature.

/** Property name under which a chart publishes its snapshot function. */
export const CHART_EXPORT_PROP = '__mdChartDataUrl';

/** Class of the element a chart renders into (and registers its handle on). */
export const CHART_EXPORT_SELECTOR = '.echart';

/** An element that may carry a chart snapshot function. */
export interface ChartExportHost extends HTMLElement {
  /** Returns an ECharts data URL for the current chart state. */
  [CHART_EXPORT_PROP]?: () => string;
}
