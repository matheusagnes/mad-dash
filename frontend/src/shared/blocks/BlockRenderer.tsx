// Rich-block dispatcher. Declarative blocks in, React out. The same contract
// serves the studio and the embed entry.
//
// Ported from the reference embed dispatcher; chat-only interactive blocks
// (confirm, composite dashboard) are not rendered in mad-dash v1 — their types
// stay in the contract but resolve to null here.

import type { ReactNode } from 'react';
import type { Block, TableColumn } from './types';
import type { EChartClickParams } from './echarts/EChart';
import { Badge } from './Badge';
import { Callout } from './Callout';
import { BrazilMap } from './BrazilMap';
import { PointsMap } from './PointsMap';
import { ChartBlock } from './ChartBlock';
import type { TableReader } from '../table/reading';
import { DataTable } from './DataTable';
import { OwnTable } from '../own/OwnTable';
import { Detail } from './Detail';
import { Gantt } from './Gantt';
import { Kpis } from './Kpis';
import { Stages } from './Stages';
import { ListCard } from './ListCard';
import { labeled } from './names';
import { Notices } from './Notices';
import { PivotTable, type PivotCellClickInfo } from './PivotTable';
import { Progress } from './Progress';
import { Timeline } from './Timeline';
import { Trend } from './Trend';
import { isEChartable } from './echarts/options';
import './shapes.css';

interface Props {
  block: Block;
  /** Lets a table be sorted, filtered and paged on the server. */
  table?: TableReader;
  /** What goes next to the name of a column of a table without a reader. */
  tableHeader?: (column: TableColumn) => ReactNode;
  /** Chart data-point click (drill-down); forwarded to EChart. */
  onDataClick?: (params: EChartClickParams) => void;
  /** Pivot cell click (drill-down); forwarded to PivotTable. */
  onPivotCellClick?: (info: PivotCellClickInfo) => void;
  /** Table row click (drill-down); forwarded to DataTable with the original row index. */
  onTableRowClick?: (rowIndex: number, column: string) => void;
  /** Columns of a table whose click does something else. */
  tableActions?: string[];
}

export function BlockRenderer(props: Props) {
  const drawn = drawBlock(props);
  if (!('notices' in props.block) || !props.block.notices) return drawn;
  return (
    <div className="block-noticed">
      {drawn}
      <Notices items={props.block.notices} />
    </div>
  );
}

function drawBlock({
  block: sent,
  table,
  tableHeader,
  onDataClick,
  onPivotCellClick,
  onTableRowClick,
  tableActions,
}: Props) {
  if (isEChartable(sent)) return <ChartBlock block={sent} onDataClick={onDataClick} />;
  const block = labeled(sent);
  const onItemClick = onDataClick && ((dataIndex: number) => onDataClick({ dataIndex }));
  switch (block.type) {
    case 'kpis':
      return <Kpis block={block} onItemClick={onItemClick} />;
    case 'map_br':
      return <BrazilMap block={block} onStateClick={onItemClick} />;
    case 'map_points':
      return <PointsMap block={block} onPinClick={onItemClick} />;
    case 'gantt':
      return <Gantt block={block} onTaskClick={onItemClick} />;
    case 'table':
      if (block.html) return <OwnTable block={block} code={block.html} />;
      return (
        <DataTable
          block={block}
          onRowClick={onTableRowClick}
          actions={tableActions}
          reader={table}
          headerOf={tableHeader}
        />
      );
    case 'pivot':
      return <PivotTable block={block} onCellClick={onPivotCellClick} reader={table} />;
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
    case 'confirm':
    case 'dashboard':
      // Chat-only interactive/composite blocks — not rendered in mad-dash.
      return null;
    default:
      return null;
  }
}
