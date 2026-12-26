// Labeled linear progress bars (value/max). Good for goal completion, budget
// usage per category, utilization.

import { BlockHead } from './BlockHead';
import type { ProgressBlock } from './types';
import { focusIfScrolls } from './focus-if-scrolls';
import { formatNumber } from './format';

export function Progress({ block }: { block: ProgressBlock }) {
  return (
    <div className="block" ref={focusIfScrolls}>
      <BlockHead title={block.title} />
      <div className="prog">
        {block.items.map((it, i) => {
          const pct = it.max
            ? Math.max(0, Math.min(100, (it.value / it.max) * 100))
            : Math.max(0, Math.min(100, it.value));
          const right = it.max
            ? `${formatNumber(it.value, block.format)} / ${formatNumber(it.max, block.format)}`
            : `${Math.round(pct)}%`;
          return (
            <div className="prog-row" key={i}>
              <div className="prog-head">
                <span className="prog-lbl">{it.label}</span>
                <span className="prog-val">{it.sub ?? right}</span>
              </div>
              <div className="prog-track">
                <div
                  className={'prog-fill tone-' + (it.tone ?? 'accent')}
                  style={{ width: `${pct}%` }}
                />
              </div>
            </div>
          );
        })}
      </div>
    </div>
  );
}
