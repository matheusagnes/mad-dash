import { Markdown } from '../notes/Markdown';
import { BlockHead } from './BlockHead';
import type { ListBlock } from './types';
import { focusIfScrolls } from './focus-if-scrolls';
import { Badge } from './Badge';
import { rankingOf } from './ranking';
import { rightTexts } from './read-rows';

export function ListCard({ block }: { block: ListBlock }) {
  if (block.template) {
    const { template, fillOf } = rankingOf(block);
    return (
      <div className="block" ref={focusIfScrolls}>
        <BlockHead title={block.title} />
        <ol className="lst lst-ranking">
          {block.items.map((_, i) => (
            <li className="lst-item" key={i}>
              <div className="lst-main">
                <Markdown text={template} fill={fillOf(i)} />
              </div>
            </li>
          ))}
        </ol>
      </div>
    );
  }
  const right = rightTexts(block);
  return (
    <div className="block" ref={focusIfScrolls}>
      <BlockHead title={block.title} />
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
