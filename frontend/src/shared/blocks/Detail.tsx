// Key-value record card for a single entity (e.g. a `read_<entity>` result).

import type { DetailBlock } from './types';
import { focusIfScrolls } from './focus-if-scrolls';

export function Detail({ block }: { block: DetailBlock }) {
  return (
    <div className="block" ref={focusIfScrolls}>
      {block.title && (
        <div className="block-head"><span className="block-title">{block.title}</span></div>
      )}
      <div className="detail">
        {block.items.map((it, i) => (
          <div className="dt-row" key={i}>
            <span className="dt-k">{it.label}</span>
            <span className={'dt-v' + (it.tone ? ' tone-' + it.tone : '')}>{it.value}</span>
          </div>
        ))}
      </div>
    </div>
  );
}
