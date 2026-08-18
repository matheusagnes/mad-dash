import type { CSSProperties } from 'react';
import type { Kpi, KpisBlock } from './types';
import { formatNumber } from './format';
import { InfoHint } from './InfoHint';

/**
 * The server sends `value` as a CANONICAL, locale-free string (BlockBuilder
 * never locale-formats). When the item carries a descriptor and the value is
 * a plain number, re-render it in the viewer's locale; anything else — an
 * already-formatted string, a non-numeric value — passes through untouched.
 *
 * The pass-through is deliberate and stays: a KPI reading `2026` is a year and
 * a KPI reading `4587` is an order number, and localizing every numeric string
 * would print `2.026` and `4.587`. Deciding whether a value is a MEASURE needs
 * the column's name and the shape of the whole column, neither of which
 * survives into a single KPI item — so the server decides and says so with a
 * descriptor (model widgets inherit it from the dataset field's semanticType,
 * SQL widgets get it inferred by App\Services\Widgets\SqlColumnFormats). No
 * descriptor means "nothing here proves this is a measure", and the honest
 * rendering of that is the raw value.
 *
 * An EMPTY value is not a missing item: BlockBuilder emits '' for a null
 * metric precisely so the box survives and can show a placeholder instead of
 * vanishing from the grid.
 */
function kpiValue(k: Kpi): string | null {
  if (k.value.trim() === '') return null;
  if (!k.format) return k.value;
  const n = Number(k.value);
  return Number.isFinite(n) ? formatNumber(n, k.format) : k.value;
}

export function Kpis({ block }: { block: KpisBlock }) {
  const boxed = block.variant === 'boxed';
  const empty = block.emptyText ?? '—';

  return (
    <div className="block-pad block">
      <div
        className={'kpis' + (block.columns ? ' kpis-fixed' : '')}
        style={
          block.columns ? ({ '--kpi-cols': String(block.columns) } as CSSProperties) : undefined
        }
      >
        {block.items.map((k, i) => {
          const value = kpiValue(k);
          return (
            <div
              className={'kpi tone-' + (k.tone ?? 'neutral') + (boxed ? ' kpi-boxed' : '')}
              key={i}
              style={k.color ? ({ '--blk-accent': k.color } as CSSProperties) : undefined}
            >
              <div className="kpi-lbl">
                {k.label}
                {k.info && <InfoHint text={k.info} className="kpi-info" size={11} />}
              </div>
              <div className={'kpi-val' + (value === null ? ' kpi-empty' : '')}>
                {value ?? empty}
              </div>
              <div className="kpi-foot">
                {k.delta ? (
                  // Tone comes from the CSS rule on .up/.down — an inline color
                  // here used to paint every delta green, down arrows included.
                  <span className={'kpi-delta ' + (k.dir === 'down' ? 'down' : 'up')}>
                    {k.dir === 'down' ? '↓' : '↑'} {k.delta}
                  </span>
                ) : null}
                {k.sub ? <span className="kpi-sub">{k.sub}</span> : null}
              </div>
            </div>
          );
        })}
      </div>
    </div>
  );
}
