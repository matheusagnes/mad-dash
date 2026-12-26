// The free text that an author gives as the unit of the numbers ("R$", "orders").

import type { Axes, Block, BlockFormat } from './types';

/** A currency says itself: "R$ 12 USD" cannot happen. */
export const withUnit = (text: string, unit?: string, format?: BlockFormat): string =>
  unit && format?.kind !== 'currency' ? `${text} ${unit}` : text;

const WITH_AXIS = ['bar', 'bars', 'line', 'area', 'combo', 'waterfall', 'boxplot'];

const isMoney = (block: Block) =>
  'series' in block
    ? block.series.length > 0 &&
      block.series.every((s) => 'format' in s && s.format?.kind === 'currency')
    : 'format' in block && block.format?.kind === 'currency';

/** The unit names the axis of the values, unless the author gave it a name. */
export function namedByUnit<T extends Block>(block: T): T {
  if (!('unit' in block) || !block.unit || !WITH_AXIS.includes(block.type)) return block;
  const { axes, percent } = block as { axes?: Axes; percent?: boolean };
  if (axes?.y || percent || isMoney(block)) return block;
  return { ...block, axes: { ...axes, y: block.unit } };
}

/** The unit of a drawing without an axis to have it, for beside the title. */
export const looseUnit = (block: Block): string | undefined =>
  'unit' in block && !WITH_AXIS.includes(block.type) && !isMoney(block) ? block.unit : undefined;
