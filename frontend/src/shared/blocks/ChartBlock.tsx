import { formatCompact } from './format';
import { useTranslation } from 'react-i18next';
import { EChart, type EChartClickParams } from './echarts/EChart';
import type { EChartableBlock } from './echarts/options';
import { ScaleLegend } from './ScaleLegend';

/** The cells of the charts that are read by color. */
function scaleOf(block: EChartableBlock) {
  if (block.type === 'calendar') return { cells: block.days, hasGaps: true };
  if (block.type !== 'heatmap') return null;
  const cells = block.values.flatMap((row, y) =>
    row.flatMap((value, x) => (value === null ? [] : [{ value, shade: block.shades[y]?.[x] }])),
  );
  return { cells, hasGaps: cells.length < block.values.length * block.xLabels.length };
}

// All charts render via ECharts (rich tooltip, legends, animation, live dark mode).
export function ChartBlock({
  block,
  onDataClick,
}: {
  block: EChartableBlock;
  onDataClick?: (params: EChartClickParams) => void;
}) {
  const { t } = useTranslation();
  const unit = 'unit' in block ? block.unit : undefined;
  const scale = scaleOf(block);
  return (
    <div className="block-chart block">
      <div className="block-head">
        <span className="block-title">{block.title}</span>
        {unit && <span className="block-unit">{unit}</span>}
      </div>
      {block.type === 'gauge' && block.goal && (
        <p className="block-goal-context">
          {t('goalPeriod', { from: block.goal.from, to: block.goal.to })}
          <br />
          {t('goalProgress', {
            value: formatCompact(block.value, block.format),
            target: formatCompact(block.goal.target, block.format),
            percent: formatCompact(block.value / block.goal.target, {
              kind: 'percent',
              decimals: 1,
            }),
          })}
        </p>
      )}
      <EChart block={block} onDataClick={onDataClick} />
      {scale && 'format' in block && <ScaleLegend {...scale} format={block.format} />}
    </div>
  );
}
