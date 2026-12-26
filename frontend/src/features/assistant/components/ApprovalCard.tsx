/**
 * Human-in-the-loop gate. Tools that delete, publish, share or touch a
 * connection pause the agent run and surface here; the verdict goes back as a
 * `decisions` map on the next POST /ai/chat, which resumes the same turn.
 *
 * `subject` is the name the server read from the database, so it is what will
 * really be affected. The arguments were written by the model.
 */
import { ShieldAlert } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/shared/ui/button';
import type { PendingApproval } from '../chat-store';
import { toolLabelKey } from '../tool-labels';

/** One-line, human-readable digest of the tool arguments. */
export function summarizeArgs(args: unknown): string {
  if (args === null || args === undefined) return '';
  if (typeof args === 'string') return args;
  if (typeof args !== 'object') return String(args);
  return Object.entries(args as Record<string, unknown>)
    .filter(([, value]) => value !== null && value !== undefined && value !== '')
    .map(
      ([key, value]) =>
        `${key}: ${typeof value === 'object' ? JSON.stringify(value) : String(value)}`,
    )
    .join(' · ');
}

export function ApprovalCard({
  approval,
  disabled,
  onDecide,
}: {
  approval: PendingApproval;
  disabled?: boolean;
  onDecide: (id: string, approved: boolean) => void;
}) {
  const { t } = useTranslation();
  const summary = summarizeArgs(approval.args);

  return (
    <div
      className="rounded-md border border-destructive/40 bg-destructive/5 p-2.5 text-xs"
      data-testid="approval-card"
    >
      <p className="flex items-center gap-1.5 font-semibold text-foreground">
        <ShieldAlert className="h-3.5 w-3.5 shrink-0 text-destructive" aria-hidden />
        {t('assistant:approval.title')}
      </p>
      <p className="mt-1 text-muted-foreground">{t(toolLabelKey(approval.toolName, 'running'))}</p>
      {approval.subject && (
        <p className="mt-1 break-words font-medium text-foreground">{approval.subject}</p>
      )}
      {approval.unavailable && (
        <p className="mt-1 text-foreground">{t('assistant:approval.unavailable')}</p>
      )}
      {summary !== '' && (
        <p className="mt-1 break-words font-mono text-[11px] text-muted-foreground">{summary}</p>
      )}
      <div className="mt-2 flex gap-2">
        <Button
          size="sm"
          variant="destructive"
          disabled={disabled || approval.unavailable}
          onClick={() => onDecide(approval.id, true)}
        >
          {t('assistant:approval.approve')}
        </Button>
        <Button
          size="sm"
          variant="outline"
          disabled={disabled}
          onClick={() => onDecide(approval.id, false)}
        >
          {t('assistant:approval.reject')}
        </Button>
      </div>
    </div>
  );
}
