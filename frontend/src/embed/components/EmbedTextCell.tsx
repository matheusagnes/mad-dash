// One read-only markdown card. No header, no actions, no data — a text card
// in the embed is nothing but prose, rendered by the embed's own tiny
// markdown renderer (lib/markdown).
//
// variant 'callout' draws the shared block banner instead, with the rendered
// markdown passed as children — same component the studio and the public page
// use, so an authored banner looks identical everywhere.
import { Callout } from '@/shared/blocks/Callout';
import { renderMarkdown } from '../lib/markdown';
import type { EmbedTextItem } from '../types';

export function EmbedTextCell({ item }: { item: EmbedTextItem }) {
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
