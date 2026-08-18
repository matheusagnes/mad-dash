/**
 * One line of tool activity inside an assistant bubble: a spinner while the
 * call runs, then a check / alert glyph with a short human label.
 *
 * The chip is terse by default — the dock is narrow — but it is also the only
 * place the raw tool payload is visible, so clicking it expands a collapsed
 * `<pre>` with the pretty-printed input and output. That is what turns "SQL
 * validado" into something debuggable when the agent gets an answer wrong.
 * The raw tool name stays in `title` either way.
 */
import { AlertTriangle, Check, ChevronDown, Loader2, ShieldOff } from 'lucide-react';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import type { ToolPart } from '../chat-store';
import { toolLabelKey } from '../tool-labels';

const ICONS = {
  running: Loader2,
  done: Check,
  error: AlertTriangle,
  denied: ShieldOff,
} as const;

/**
 * Tool payloads arrive either as a JSON value or as a JSON-encoded STRING
 * (the SDK stores results that way). Both are pretty-printed; anything that
 * refuses to parse falls back to its raw text.
 */
export function formatPayload(value: unknown): string | null {
  if (value === null || value === undefined) return null;

  if (typeof value === 'string') {
    const trimmed = value.trim();
    if (trimmed === '') return null;
    try {
      return JSON.stringify(JSON.parse(trimmed), null, 2);
    } catch {
      return value;
    }
  }

  try {
    const json = JSON.stringify(value, null, 2);
    return json === undefined || json === '{}' || json === '[]' ? null : json;
  } catch {
    return String(value);
  }
}

export function ToolActivityChip({ part }: { part: ToolPart }) {
  const { t } = useTranslation();
  const [expanded, setExpanded] = useState(false);
  const detailsId = useId();

  const Icon = ICONS[part.status];
  const label = t(toolLabelKey(part.toolName, part.status));
  const input = formatPayload(part.input);
  const output = formatPayload(part.output);
  const expandable = input !== null || output !== null;

  const chip = (
    <>
      <Icon
        className={cn(
          'h-3 w-3 shrink-0',
          part.status === 'running' && 'animate-spin',
          part.status === 'done' && 'text-[var(--pos)]',
        )}
        aria-hidden
      />
      <span className="truncate">{label}</span>
    </>
  );

  const className = cn(
    'inline-flex max-w-full items-center gap-1.5 rounded-md border border-border bg-muted/50 px-2 py-1 text-left text-xs',
    part.status === 'error' && 'border-destructive/40 text-destructive',
    part.status === 'denied' && 'text-muted-foreground',
  );

  if (!expandable) {
    return (
      <span
        className={className}
        title={part.toolName}
        data-status={part.status}
        data-tool={part.toolName}
      >
        {chip}
      </span>
    );
  }

  return (
    <div className="flex max-w-full flex-col gap-1" data-tool={part.toolName}>
      <button
        type="button"
        className={cn(className, 'hover:bg-muted')}
        title={part.toolName}
        data-status={part.status}
        aria-expanded={expanded}
        aria-controls={detailsId}
        aria-label={t(expanded ? 'assistant:tools.hideDetails' : 'assistant:tools.details')}
        onClick={() => setExpanded((open) => !open)}
      >
        {chip}
        <ChevronDown
          className={cn('h-3 w-3 shrink-0 transition-transform', expanded && 'rotate-180')}
          aria-hidden
        />
      </button>
      {expanded && (
        <div id={detailsId} className="flex flex-col gap-1">
          {input !== null && (
            <pre className="max-h-40 overflow-auto rounded-md bg-muted p-1.5 font-mono text-[10px] leading-snug">
              <span className="block font-sans font-semibold text-muted-foreground">
                {t('assistant:tools.input')}
              </span>
              {input}
            </pre>
          )}
          {output !== null && (
            <pre className="max-h-40 overflow-auto rounded-md bg-muted p-1.5 font-mono text-[10px] leading-snug">
              <span className="block font-sans font-semibold text-muted-foreground">
                {t('assistant:tools.output')}
              </span>
              {output}
            </pre>
          )}
        </div>
      )}
    </div>
  );
}
