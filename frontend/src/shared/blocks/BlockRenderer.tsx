// Rich-block dispatcher. Declarative blocks in, React out. The same contract
// serves the studio and the embed entry.
//
// Ported from the reference embed dispatcher; chat-only interactive blocks
// (confirm, composite dashboard) and the MapBr cartogram are not rendered in
// mad-dash v1 — their types stay in the contract but resolve to null here.

import type { Block } from './types';
import type { EChartClickParams } from './echarts/EChart';
import { Badge } from './Badge';
import { Callout } from './Callout';
import { ChartBlock } from './ChartBlock';
import type { TableReader } from '../table/reading';
import { DataTable } from './DataTable';
import { Detail } from './Detail';
import { Kpis } from './Kpis';
import { Stages } from './Stages';
import { ListCard } from './ListCard';
import { named } from './names';
import { PivotTable, type PivotCellClickInfo } from './PivotTable';
import { Progress } from './Progress';
import { Timeline } from './Timeline';
import { Trend } from './Trend';

interface Props {
  block: Block;
  /** Lets a table be sorted, filtered and paged on the server. */
  table?: TableReader;
  /** Chart data-point click (drill-down); forwarded to EChart. */
  onDataClick?: (params: EChartClickParams) => void;
  /** Pivot cell click (drill-down); forwarded to PivotTable. */
  onPivotCellClick?: (info: PivotCellClickInfo) => void;
  /** Table row click (drill-down); forwarded to DataTable with the original row index. */
  onTableRowClick?: (rowIndex: number) => void;
}

export function BlockRenderer({
  block: sent,
  table,
  onDataClick,
  onPivotCellClick,
  onTableRowClick,
}: Props) {
  const block = named(sent);
  switch (block.type) {
    case 'kpis':
      return <Kpis block={block} />;
    case 'bar':
    case 'bars':
    case 'line':
    case 'donut':
    case 'area':
    case 'gauge':
    case 'funnel':
    case 'scatter':
    case 'heatmap':
    case 'combo':
      return <ChartBlock block={block} onDataClick={onDataClick} />;
    case 'table':
      return <DataTable block={block} onRowClick={onTableRowClick} reader={table} />;
    case 'pivot':
      return <PivotTable block={block} onCellClick={onPivotCellClick} />;
    case 'list':
      return <ListCard block={block} />;
    case 'stages':
      // DOM renderer, deliberately NOT in the ChartBlock group (see Stages.tsx).
      return <Stages block={block} />;
    case 'progress':
      return <Progress block={block} />;
    case 'trend':
      return <Trend block={block} />;
    case 'timeline':
      return <Timeline block={block} />;
    case 'detail':
      return <Detail block={block} />;
    case 'callout':
      return <Callout block={block} />;
    case 'badges':
      return (
        <div className="badge-row">
          {block.items.map((b, i) => (
            <Badge key={i} b={b} />
          ))}
        </div>
      );
    case 'map_br':
      // MapBr renderer intentionally not ported in mad-dash v1.
      return null;
    case 'confirm':
    case 'dashboard':
      // Chat-only interactive/composite blocks — not rendered in mad-dash.
      return null;
    default:
      return null;
  }
}
