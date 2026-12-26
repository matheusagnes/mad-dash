import { formatCompact } from './format';
import { EChart, type EChartClickParams } from './echarts/EChart';
import type { EChartableBlock } from './echarts/options';
import { scaleOf } from './scale';
import { ScaleLegend } from './ScaleLegend';
import { blockTexts } from './texts';

// All charts render via ECharts (rich tooltip, legends, animation, live dark mode).
export function ChartBlock({
  block,
  onDataClick,
}: {
  block: EChartableBlock;
  onDataClick?: (params: EChartClickParams) => void;
}) {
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
          {blockTexts().goalPeriod(block.goal.from, block.goal.to)}
          <br />
          {blockTexts().goalProgress(
            formatCompact(block.value, block.format),
            formatCompact(block.goal.target, block.format),
            formatCompact(block.value / block.goal.target, { kind: 'percent', decimals: 1 }),
          )}
        </p>
      )}
      <EChart block={block} onDataClick={onDataClick} />
      {scale && 'format' in block && <ScaleLegend {...scale} format={block.format} />}
    </div>
  );
}
