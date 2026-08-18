// Highlighted insight / alert box. Flags attention without a chart.
//
// Doubles as the renderer for a dashboard TEXT card with variant 'callout':
// those carry markdown, which each entry renders with its own tiny renderer,
// so the caller passes the rendered nodes as `children` and leaves block.text
// empty. One component ⇒ the banner is identical in studio, embed and public.
//
// FILLING ITS CELL. Every other block stretches to the height its author gave
// the cell, through `.cell-block > .block`. A callout cannot take that route:
// those rules flatten the chrome (border, background, shadow) and the accent
// border IS the callout. So it declares `block-fill` instead — themed in both
// stylesheets as `height:100%; box-sizing:border-box`, which is inert wherever
// the parent height is indefinite and stretches wherever it is not. Without
// it a reflowed card leaves dead space under the banner at phone width, in all
// three skins, since the same component draws all three.

import type { ReactNode } from 'react';
import type { CalloutBlock, CalloutIntent } from './types';
import { Icon } from './Icon';

const ICON: Record<CalloutIntent, string> = {
  info: 'spark',
  pos: 'check',
  warn: 'alert',
  neg: 'alert',
};

export function Callout({ block, children }: { block: CalloutBlock; children?: ReactNode }) {
  const intent: CalloutIntent = block.intent ?? 'info';
  return (
    <div className={'callout block-fill ' + intent}>
      <span className="callout-ico"><Icon name={ICON[intent]} size={15} /></span>
      <div className="callout-body">
        {block.title && <div className="callout-title">{block.title}</div>}
        {/* The reference rendered chat markdown here (renderRich); mad-dash has
            no chat rich-text pipeline, so a block's text renders as plain text.
            A text CARD passes already-rendered markdown as children instead. */}
        <div className="callout-text">{children ?? block.text}</div>
      </div>
    </div>
  );
}
