import { formatCompact } from './format';
import { useTranslation } from 'react-i18next';
import type {
  AreaBlock,
  BarBlock,
  BarsBlock,
  ComboBlock,
  DonutBlock,
  FunnelBlock,
  GaugeBlock,
  HeatmapBlock,
  LineBlock,
  ScatterBlock,
} from './types';
import { EChart, type EChartClickParams } from './echarts/EChart';
import { isEChartable } from './echarts/options';

type ChartBlockT =
  | BarBlock
  | BarsBlock
  | LineBlock
  | DonutBlock
  | AreaBlock
  | GaugeBlock
  | FunnelBlock
  | ScatterBlock
  | HeatmapBlock
  | ComboBlock;

// All charts render via ECharts (rich tooltip, legends, animation, live dark
// mode). The reference also handled map_br here (tile-grid cartogram); the
// MapBr renderer is not ported in mad-dash v1, so map_br is out of this union.
export function ChartBlock({
  block,
  onDataClick,
}: {
  block: ChartBlockT;
  onDataClick?: (params: EChartClickParams) => void;
}) {
  const { t } = useTranslation();
  const unit = 'unit' in block ? block.unit : undefined;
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
      {isEChartable(block) && <EChart block={block} onDataClick={onDataClick} />}
    </div>
  );
}
