import { BlockHead } from './BlockHead';
import { EChart, type EChartClickParams } from './echarts/EChart';
import type { EChartableBlock } from './echarts/options';
import { goalLines } from './period-goal';
import { scaleOf } from './scale';
import { ScaleLegend } from './ScaleLegend';
import { looseUnit } from './unit';

// All charts render via ECharts (rich tooltip, legends, animation, live dark mode).
export function ChartBlock({
  block,
  onDataClick,
}: {
  block: EChartableBlock;
  onDataClick?: (params: EChartClickParams) => void;
}) {
  const scale = scaleOf(block);
  return (
    <div className="block-chart block">
      <BlockHead title={block.title} unit={looseUnit(block)} />
      {block.type === 'gauge' && block.goal && (
        <p className="block-goal-context">
          {goalLines(block).map(({ text, tone }) => (
            <span key={text} className={tone && `tone-${tone}`}>
              {text}
            </span>
          ))}
        </p>
      )}
      <EChart block={block} onDataClick={onDataClick} />
      {scale && 'format' in block && <ScaleLegend {...scale} format={block.format} />}
    </div>
  );
}
