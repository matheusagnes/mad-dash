import type { CSSProperties } from 'react';
import type { MapBrBlock } from './types';
import { type Drawing, placeId, placeName } from './brazil-map';
import { dataActionLabel } from './accessibility';
import { formatCompact, formatNumber } from './format';
import { ScaleLegend } from './ScaleLegend';
import { blockTexts } from './texts';
import { useOutlines } from './use-outlines';

export function BrazilMap({
  block,
  onStateClick,
}: {
  block: MapBrBlock;
  onStateClick?: (index: number) => void;
}) {
  const { drawing, hasFailed, retry } = useOutlines(block.region);
  const texts = blockTexts();
  return (
    <div className="block-chart block-brazil block">
      <div className="block-head">
        <span className="block-title">{block.title}</span>
        {block.unit && <span className="block-unit">{block.unit}</span>}
      </div>
      {drawing ? (
        <Places block={block} drawing={drawing} onClick={onStateClick} />
      ) : (
        <div className="brazil brazil-wait" role="status">
          {hasFailed ? texts.mapFailed : texts.mapLoading}
          {hasFailed && (
            <button type="button" onClick={retry}>
              {texts.retry}
            </button>
          )}
        </div>
      )}
      <ScaleLegend
        cells={block.data}
        format={block.format}
        hasGaps={drawing !== null && block.data.length < drawing.places.length}
      />
    </div>
  );
}

function Places({
  block,
  drawing,
  onClick,
}: {
  block: MapBrBlock;
  drawing: Drawing;
  onClick?: (index: number) => void;
}) {
  const byId = new Map(block.data.map((d, index) => [placeId(d), { ...d, index }]));
  const unit = block.unit ? ` ${block.unit}` : '';
  const outside = drawing.places.filter(({ id, path }) => !path && byId.has(id));
  return (
    <>
      <svg className="brazil" viewBox={drawing.view} role="group" aria-label={block.title}>
        {drawing.places.map(({ id, name, path }) => {
          if (!path) return null;
          const place = byId.get(id);
          const text = `${name}: ${place ? formatNumber(place.value, block.format) + unit : blockTexts().noData}`;
          const click = place?.k && onClick ? () => onClick(place.index) : undefined;
          const strength = place ? 12 + 88 * (place.shade?.strength ?? 0) : 0;
          return (
            <path
              key={id}
              d={path}
              className={
                place
                  ? `brazil-state look-${place.shade?.tone ?? 'size'}${click ? ' brazil-click' : ''}`
                  : 'brazil-state brazil-none'
              }
              style={place ? ({ '--look-mix': `${strength}%` } as CSSProperties) : undefined}
              role={click ? 'button' : 'img'}
              tabIndex={click ? 0 : undefined}
              // Hundreds of municipalities without data would hide the ones that have it.
              aria-hidden={block.region && !place ? true : undefined}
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
        {drawing.places.map(({ id, name, at }) => {
          const place = byId.get(id);
          if (!at) return null;
          return (
            <text key={id} x={at[0]} y={at[1]} className="brazil-name" aria-hidden="true">
              {name}
              {place && (
                <tspan x={at[0]} dy="1.15em">
                  {formatCompact(place.value, block.format)}
                </tspan>
              )}
            </text>
          );
        })}
      </svg>
      {outside.length > 0 && (
        <p className="brazil-outside">
          {blockTexts().offMap}{' '}
          {outside
            .map(({ id }) => byId.get(id)!)
            .map((place) => `${placeName(place)} ${formatNumber(place.value, block.format)}${unit}`)
            .join(' · ')}
        </p>
      )}
    </>
  );
}
