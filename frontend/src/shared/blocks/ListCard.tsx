import type { ListBlock } from './types';
import { focusIfScrolls } from './focus-if-scrolls';
import { Badge } from './Badge';
import { rightTexts } from './read-rows';

export function ListCard({ block }: { block: ListBlock }) {
  const right = rightTexts(block);
  return (
    <div className="block" ref={focusIfScrolls}>
      <div className="block-head">
        <span className="block-title">{block.title}</span>
      </div>
      <div className="lst">
        {block.items.map((it, i) => (
          <div className="lst-item" key={i}>
            <div className="lst-main">
              <div className="lst-title">{it.title}</div>
              {it.sub && <div className="lst-sub">{it.sub}</div>}
            </div>
            {right[i] && <div className="lst-right">{right[i]}</div>}
            {it.badge && <Badge b={it.badge} />}
          </div>
        ))}
      </div>
    </div>
  );
}
