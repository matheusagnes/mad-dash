// ECharts core — MODULAR import (tree-shake): only the charts and components
// the blocks use. SVG renderer: crisp at any zoom, smaller bundle than canvas
// and print-friendly (dashboards).

import * as echarts from 'echarts/core';
import {
  BarChart,
  LineChart,
  PieChart,
  GaugeChart,
  FunnelChart,
  ScatterChart,
  HeatmapChart,
} from 'echarts/charts';
import {
  GridComponent,
  TooltipComponent,
  LegendComponent,
  VisualMapComponent,
  // Timeline event markers (shared/blocks/echarts/options.ts::eventMarkLine).
  // A modular build DROPS every `markLine` in the option when this is not
  // registered — silently, with no warning — so the option is built, the
  // tests that assert on it pass, and nothing is ever drawn.
  MarkLineComponent,
} from 'echarts/components';
import { SVGRenderer } from 'echarts/renderers';

echarts.use([
  BarChart,
  LineChart,
  PieChart,
  GaugeChart,
  FunnelChart,
  ScatterChart,
  HeatmapChart,
  GridComponent,
  TooltipComponent,
  LegendComponent,
  VisualMapComponent,
  MarkLineComponent,
  SVGRenderer,
]);

export { echarts };
