import type { CSSProperties } from 'react';
import type { MapBrBlock } from './types';
import { BRAZIL_STATES, BRAZIL_VIEW } from './brazil-states';
import { dataActionLabel } from './accessibility';
import { formatCompact, formatNumber } from './format';
import { ScaleLegend } from './ScaleLegend';
import { blockTexts } from './texts';

/** The names do not fit in these. They are in the title of the state and in the data. */
const SMALL = new Set(['AL', 'DF', 'ES', 'PB', 'PE', 'RJ', 'RN', 'SE']);

export function BrazilMap({
  block,
  onStateClick,
}: {
  block: MapBrBlock;
  onStateClick?: (index: number) => void;
}) {
  const byState = new Map(block.data.map((d, index) => [d.uf, { ...d, index }]));
  const unit = block.unit ? ` ${block.unit}` : '';
  return (
    <div className="block-chart block-brazil block">
      <div className="block-head">
        <span className="block-title">{block.title}</span>
        {block.unit && <span className="block-unit">{block.unit}</span>}
      </div>
      <svg className="brazil" viewBox={BRAZIL_VIEW} role="group" aria-label={block.title}>
        {Object.entries(BRAZIL_STATES).map(([uf, [outline]]) => {
          const state = byState.get(uf);
          const text = `${uf}: ${state ? formatNumber(state.value, block.format) + unit : blockTexts().noData}`;
          const click = state?.k && onStateClick ? () => onStateClick(state.index) : undefined;
          const strength = state ? 12 + 88 * (state.shade?.strength ?? 1) : 0;
          return (
            <path
              key={uf}
              d={outline}
              className={
                state
                  ? `brazil-state look-${state.shade?.tone ?? 'size'}${click ? 'brazil-click' : ''}`
                  : 'brazil-state brazil-none'
              }
              style={state ? ({ '--look-mix': `${strength}%` } as CSSProperties) : undefined}
              role={click ? 'button' : 'img'}
              tabIndex={click ? 0 : undefined}
              aria-label={click ? dataActionLabel([text]) : text}
              onClick={click}
              onKeyDown={
                click &&
                ((event) => {
                  if (event.key !== 'Enter' && event.key !== ' ') return;
                  event.preventDefault();
                  click();
                })
              }
            >
              <title>{text}</title>
            </path>
          );
        })}
        {Object.entries(BRAZIL_STATES).map(([uf, [, x, y]]) => {
          const state = byState.get(uf);
          if (SMALL.has(uf)) return null;
          return (
            <text key={uf} x={x} y={y} className="brazil-name" aria-hidden="true">
              {uf}
              {state && (
                <tspan x={x} dy="1.15em">
                  {formatCompact(state.value, block.format)}
                </tspan>
              )}
            </text>
          );
        })}
      </svg>
      <ScaleLegend cells={block.data} format={block.format} hasGaps={block.data.length < 27} />
    </div>
  );
}
