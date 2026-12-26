/**
 * One turn in the transcript. User turns are a compact accent-tinted bubble;
 * assistant turns render as flowing text (no bubble chrome — the dock is too
 * narrow to spend on padding) with tool chips interleaved in stream order.
 *
 * An assistant turn that has produced nothing YET shows the typing indicator
 * instead: the gate is "streaming AND no parts", so the dots vanish the
 * instant the first token or tool event lands.
 */
import { Check, Copy } from 'lucide-react';
import { Fragment, useEffect, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { PlanCard } from '@/features/lake/components/PlanCard';
import { TransformPlanCard } from '@/features/transforms/components/TransformPlanCard';
import { cn } from '@/lib/cn';
import type { ChatMessage, ToolPart } from '../chat-store';
import { renderMarkdown } from '../lib/markdown';
import { RatingButtons } from './RatingButtons';
import { ToolActivityChip } from './ToolActivityChip';
import { TypingIndicator } from './TypingIndicator';

/** How long the check glyph replaces the copy glyph after a successful copy. */
const COPIED_MS = 1500;

/** Each tool that leaves a plan for the person, who approves it here with their own session. */
const PLANS: Partial<Record<string, (props: { ulid: string }) => React.ReactNode>> = {
  propose_lake_plan: PlanCard,
  propose_transform: TransformPlanCard,
};

function planOf(part: ToolPart): string {
  if (part.status !== 'done') return '';
  const output = part.output as { plan?: { ulid?: unknown } } | null | undefined;
  return typeof output?.plan?.ulid === 'string' ? output.plan.ulid : '';
}

function PlanOf({ part }: { part: ToolPart }) {
  const Card = PLANS[part.toolName];
  const ulid = planOf(part);
  return Card && ulid !== '' ? <Card ulid={ulid} /> : null;
}

/** Plain-text projection of a turn — what the copy button puts on the clipboard. */
export function messageText(message: ChatMessage): string {
  return message.parts
    .filter((part) => part.kind === 'text')
    .map((part) => part.text)
    .join('\n\n')
    .trim();
}

function CopyButton({ text }: { text: string }) {
  const { t } = useTranslation();
  const [copied, setCopied] = useState(false);
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);

  useEffect(
    () => () => {
      if (timer.current !== null) clearTimeout(timer.current);
    },
    [],
  );

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(text);
    } catch {
      return; // no clipboard permission (or no clipboard at all) — stay silent
    }
    setCopied(true);
    if (timer.current !== null) clearTimeout(timer.current);
    timer.current = setTimeout(() => setCopied(false), COPIED_MS);
  };

  return (
    <button
      type="button"
      className="inline-flex items-center gap-1 self-start rounded px-1 py-0.5 text-[10px] text-muted-foreground opacity-0 transition-opacity hover:bg-muted hover:text-foreground focus-visible:opacity-100 group-hover/message:opacity-100"
      aria-label={t(copied ? 'assistant:message.copied' : 'assistant:message.copy')}
      onClick={() => void copy()}
    >
      {copied ? (
        <Check className="h-3 w-3 text-[var(--pos)]" aria-hidden />
      ) : (
        <Copy className="h-3 w-3" aria-hidden />
      )}
      {copied ? t('assistant:message.copied') : t('assistant:message.copy')}
    </button>
  );
}

export function MessageBubble({
  message,
  streaming,
}: {
  message: ChatMessage;
  streaming?: boolean;
}) {
  const isUser = message.role === 'user';
  const text = isUser ? '' : messageText(message);

  return (
    <div
      className={cn('group/message flex flex-col gap-1.5', isUser && 'items-end')}
      data-role={message.role}
      data-testid="message"
    >
      {isUser ? (
        <div className="max-w-[92%] whitespace-pre-wrap break-words rounded-lg bg-primary/10 px-2.5 py-1.5 text-xs text-foreground">
          {message.parts.map((part) => (part.kind === 'text' ? part.text : null))}
        </div>
      ) : (
        message.parts.map((part) =>
          part.kind === 'text' ? (
            <div
              key={part.id}
              className="min-w-0 break-words text-xs leading-relaxed text-foreground"
            >
              {renderMarkdown(part.text)}
            </div>
          ) : (
            <Fragment key={part.id}>
              <ToolActivityChip part={part} />
              <PlanOf part={part} />
            </Fragment>
          ),
        )
      )}
      {streaming && !isUser && message.parts.length === 0 && <TypingIndicator />}
      {!isUser && !streaming && text !== '' && (
        <div className="flex flex-wrap items-center gap-1">
          <CopyButton text={text} />
          {message.answerId !== undefined && <RatingButtons message={message} />}
        </div>
      )}
    </div>
  );
}
