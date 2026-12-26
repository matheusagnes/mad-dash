import type { Comparison } from './types';
import { canonicalValue, formatNumber } from './format';
import { blockTexts } from './texts';

/** The lines under a number: how much it was, how much it changed. */
export function Comparisons({ items, empty = '—' }: { items?: Comparison[]; empty?: string }) {
  if (items === undefined || items.length === 0) return null;
  return (
    <dl className="cmp">
      {items.map((item, i) => (
        <div className={'cmp-row tone-' + (item.tone ?? 'neutral')} key={i}>
          <dt>{item.label || (item.goal && blockTexts().goal)}</dt>
          <dd>
            {item.dir && <span aria-hidden="true">{item.dir === 'down' ? '↓' : '↑'} </span>}
            {canonicalValue(item) ?? empty}
            {item.reached !== undefined && (
              <span className="cmp-reached">
                {' '}
                · {formatNumber(item.reached, { kind: 'percent' })} {blockTexts().reached}
              </span>
            )}
          </dd>
        </div>
      ))}
    </dl>
  );
}
