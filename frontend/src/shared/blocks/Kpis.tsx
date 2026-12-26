import type { CSSProperties } from 'react';
import type { KpisBlock } from './types';
import { focusIfScrolls } from './focus-if-scrolls';
import { canonicalValue } from './format';
import { LookChip } from './Look';
import { Comparisons } from './Comparisons';
import { InfoHint } from './InfoHint';

export function Kpis({ block }: { block: KpisBlock }) {
  const boxed = block.variant === 'boxed';
  const empty = block.emptyText ?? '—';

  return (
    <div className="block-pad block" ref={focusIfScrolls}>
      <div
        className={'kpis' + (block.columns ? ' kpis-fixed' : '')}
        style={
          block.columns ? ({ '--kpi-cols': String(block.columns) } as CSSProperties) : undefined
        }
      >
        {block.items.map((k, i) => {
          const value = canonicalValue(k);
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
              <LookChip look={k.look} />
              <Comparisons items={k.comparisons} empty={empty} />
            </div>
          );
        })}
      </div>
    </div>
  );
}
