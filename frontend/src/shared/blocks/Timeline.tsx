// Vertical event timeline. Good for status history, audit trail, order pipeline.

import type { TimelineBlock } from './types';
import { focusIfScrolls } from './focus-if-scrolls';

export function Timeline({ block }: { block: TimelineBlock }) {
  return (
    <div className="block" ref={focusIfScrolls}>
      {block.title && (
        <div className="block-head"><span className="block-title">{block.title}</span></div>
      )}
      <div className="tl">
        {block.items.map((it, i) => (
          <div className="tl-item" key={i}>
            <span className={'tl-dot tone-' + (it.tone ?? 'accent')} />
            <div className="tl-body">
              {it.time && <div className="tl-time">{it.time}</div>}
              <div className="tl-title">{it.title}</div>
              {it.sub && <div className="tl-sub">{it.sub}</div>}
            </div>
          </div>
        ))}
      </div>
    </div>
  );
}
