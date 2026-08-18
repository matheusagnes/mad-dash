import type { LucideIcon } from 'lucide-react';
import * as React from 'react';
import { cn } from '@/lib/cn';

/**
 * The studio's empty state.
 *
 * An empty list is the screen a first-time user meets most often, so it has
 * to do three jobs at once: say WHAT the missing thing is, say WHY anyone
 * would want one, and offer the one action that fixes it. `hint` carries the
 * "why" (a sentence, not a tooltip), `action` the primary move, and
 * `secondaryAction` the cheaper alternative — usually "ver exemplo".
 *
 * Everything except `title` is optional, so the older call sites that only
 * had a title keep rendering exactly as before.
 */
export interface EmptyStateProps extends React.HTMLAttributes<HTMLDivElement> {
  icon?: LucideIcon;
  title: string;
  description?: string;
  /** Usually a <Button>; rendered below the description. */
  action?: React.ReactNode;
  /** The cheaper alternative next to `action` — "ver exemplo", "limpar busca". */
  secondaryAction?: React.ReactNode;
  /**
   * One sentence explaining what this kind of object IS and why it is worth
   * creating. Rendered last, muted: teaching, not shouting.
   */
  hint?: React.ReactNode;
}

export function EmptyState({
  icon: Icon,
  title,
  description,
  action,
  secondaryAction,
  hint,
  className,
  ...props
}: EmptyStateProps) {
  return (
    <div
      className={cn(
        'flex flex-col items-center justify-center gap-3 rounded-lg border border-dashed border-border px-6 py-12 text-center',
        className,
      )}
      {...props}
    >
      {Icon && (
        <span className="flex h-12 w-12 items-center justify-center rounded-full bg-secondary text-muted-foreground">
          <Icon className="h-6 w-6" />
        </span>
      )}
      <div className="flex max-w-sm flex-col gap-1">
        <p className="text-sm font-semibold text-foreground">{title}</p>
        {description && <p className="text-sm text-muted-foreground">{description}</p>}
      </div>
      {(action || secondaryAction) && (
        <div className="mt-2 flex flex-wrap items-center justify-center gap-2">
          {action}
          {secondaryAction}
        </div>
      )}
      {hint && <p className="max-w-md text-xs leading-relaxed text-muted-foreground">{hint}</p>}
    </div>
  );
}
