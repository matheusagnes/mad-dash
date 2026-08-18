// One read-only markdown card. No header, no actions, no data — a text card
// on a public page is nothing but prose, rendered by this entry's own tiny
// markdown renderer (lib/markdown), which never interprets raw HTML and only
// links http(s) targets.
//
// variant 'callout' draws the shared block banner instead, with the rendered
// markdown passed as children.
import { Callout } from '@/shared/blocks/Callout';
import { renderMarkdown } from '../lib/markdown';
import type { PublicTextItem } from '../types';

export function PublicTextCell({ item }: { item: PublicTextItem }) {
  if (item.variant === 'callout') {
    return (
      <div className="ecell etext etext-callout">
        <Callout
          block={{ type: 'callout', intent: item.tone ?? 'info', title: item.title, text: '' }}
        >
          {renderMarkdown(item.text)}
        </Callout>
      </div>
    );
  }

  return (
    <div className={'ecell etext' + (item.variant === 'heading' ? ' etext-heading' : '')}>
      <div className="etext-body">{renderMarkdown(item.text)}</div>
    </div>
  );
}
