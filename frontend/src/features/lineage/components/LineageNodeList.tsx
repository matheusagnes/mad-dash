import { ChevronDown } from 'lucide-react';
import { createElement, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router';
import { cn } from '@/lib/cn';
import { iconFor, typeLabelKey } from '../lib/visuals';
import type { LineageNode, LineageRef } from '../types';

/** Items past this are hidden behind "mostrar mais" — a list, not a dump. */
const COLLAPSE_AFTER = 6;

/**
 * One type group of a lineage list: a header that says how many, then the
 * objects themselves as links. Groups collapse so a model used by forty
 * widgets still fits in a side panel.
 */
export function LineageNodeGroup({
  type,
  items,
  defaultOpen = true,
}: {
  type: string;
  items: (LineageNode | LineageRef)[];
  defaultOpen?: boolean;
}) {
  const { t } = useTranslation('lineage');
  const [open, setOpen] = useState(defaultOpen);
  const [expanded, setExpanded] = useState(false);
  const visible = expanded ? items : items.slice(0, COLLAPSE_AFTER);

  return (
    <div className="rounded-md border border-border">
      <button
        type="button"
        onClick={() => setOpen((value) => !value)}
        aria-expanded={open}
        className="flex w-full items-center gap-2 px-3 py-2 text-left text-sm font-medium text-foreground hover:bg-accent"
      >
        {/* createElement, not `const Icon = …`: resolving a component into a
            capitalized local inside a render body is what the react-hooks
            "static components" rule (rightly) objects to. */}
        {createElement(iconFor(type), {
          'aria-hidden': true,
          className: 'h-4 w-4 shrink-0 text-muted-foreground',
        })}
        <span className="flex-1 truncate">{t(typeLabelKey(type, items.length))}</span>
        <span className="tabular-nums text-xs text-muted-foreground">{items.length}</span>
        <ChevronDown
          aria-hidden
          className={cn('h-4 w-4 shrink-0 text-muted-foreground transition-transform', open && 'rotate-180')}
        />
      </button>

      {open && (
        <ul className="border-t border-border">
          {visible.map((item) => (
            <li key={item.id} className="border-b border-border/60 last:border-b-0">
              {item.href ? (
                <Link
                  to={item.href}
                  className="block truncate px-3 py-2 text-sm text-muted-foreground hover:bg-accent hover:text-accent-foreground"
                >
                  {item.name}
                </Link>
              ) : (
                <span className="block truncate px-3 py-2 text-sm text-muted-foreground">
                  {item.name}
                </span>
              )}
            </li>
          ))}
          {items.length > visible.length && (
            <li>
              <button
                type="button"
                onClick={() => setExpanded(true)}
                className="w-full px-3 py-2 text-left text-xs font-medium text-primary hover:underline"
              >
                {t('showMore', { count: items.length - visible.length })}
              </button>
            </li>
          )}
        </ul>
      )}
    </div>
  );
}
