import type { CSSProperties } from 'react';
import { BlockHead } from './BlockHead';
import { type Drawing, pinRadius } from './brazil-map';
import { formatNumber } from './format';
import { clickable } from './accessibility';
import { MapFrame, MapWait } from './MapFrame';
import { ScaleLegend } from './ScaleLegend';
import { blockTexts } from './texts';
import type { MapPinDatum, MapPointsBlock } from './types';
import { looseUnit } from './unit';
import { useOutlines } from './use-outlines';

/** With more than these, the Tab key would never leave the map. The list of points has them. */
const MOST_TABS = 200;

export function PointsMap({
  block,
  onPinClick,
}: {
  block: MapPointsBlock;
  onPinClick?: (index: number) => void;
}) {
  const { drawing, hasFailed, retry } = useOutlines(block.region, block.drawing);
  const hasColors = block.side !== undefined || block.pins.some(({ shade }) => shade?.tone);
  return (
    <div className="block-chart block-brazil block">
      <BlockHead title={block.title} unit={looseUnit(block)} />
      {drawing ? (
        <Pins block={block} drawing={drawing} onClick={onPinClick} />
      ) : (
        <MapWait hasFailed={hasFailed} retry={retry} />
      )}
      {hasColors && (
        <ScaleLegend
          cells={block.pins.flatMap((pin) => {
            const value = pin.value ?? pin.count;
            return value === undefined ? [] : [{ value, shade: pin.shade }];
          })}
          format={block.format}
        />
      )}
    </div>
  );
}

function Pins({
  block,
  drawing,
  onClick,
}: {
  block: MapPointsBlock;
  drawing: Drawing;
  onClick?: (index: number) => void;
}) {
  const width = Number(drawing.view.split(' ')[2]);
  const most = Math.max(0, ...block.pins.map((pin) => pin.value ?? 0));
  const say = (pin: MapPinDatum) => {
    const parts = [
      pin.value !== undefined &&
        formatNumber(pin.value, block.format) + (block.unit ? ` ${block.unit}` : ''),
      pin.count !== undefined && blockTexts().points(pin.count),
    ].filter(Boolean);
    return parts.length > 0 ? `${pin.label}: ${parts.join(' · ')}` : pin.label;
  };
  return (
    <MapFrame view={drawing.view} label={block.title} canZoom>
      {(zoom) => (
        <>
          {drawing.places.map(
            ({ id, path }) =>
              path && <path key={id} d={path} className="map-ground" aria-hidden="true" />,
          )}
          {block.pins.map((pin, index) => {
            const click = pin.k && onClick ? () => onClick(index) : undefined;
            const text = say(pin);
            const isSquare = block.side !== undefined;
            const strength =
              isSquare || pin.shade?.tone ? 12 + 88 * (pin.shade?.strength ?? 1) : 100;
            const shared = {
              ...clickable(text, click, index >= MOST_TABS),
              className: [
                isSquare ? 'map-square' : 'map-pin',
                `look-${pin.shade?.tone ?? 'size'}`,
                click && 'brazil-click',
              ]
                .filter(Boolean)
                .join(' '),
              style: { '--look-mix': `${strength}%` } as CSSProperties,
            };
            return isSquare ? (
              <rect
                key={index}
                {...shared}
                x={pin.x}
                y={pin.y}
                width={block.side}
                height={block.side}
              >
                <title>{text}</title>
              </rect>
            ) : (
              // It keeps its size on the screen, so the ones that are close come apart.
              <circle
                key={index}
                {...shared}
                cx={pin.x}
                cy={pin.y}
                r={(width * pinRadius(pin.value, most)) / zoom}
              >
                <title>{text}</title>
              </circle>
            );
          })}
        </>
      )}
    </MapFrame>
  );
}
