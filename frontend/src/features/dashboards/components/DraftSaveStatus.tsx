import { Check, Loader2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/shared/ui/button';
import { useEditorStore } from '../editor-store';

export function DraftSaveStatus({ retry, busy = false }: { retry: () => void; busy?: boolean }) {
  const { t, i18n } = useTranslation('dash');
  const saving = useEditorStore((s) => s.saving);
  const dirty = useEditorStore((s) => s.dirty);
  const error = useEditorStore((s) => s.saveError);
  const lastSavedAt = useEditorStore((s) => s.lastSavedAt);
  if (error)
    return (
      <div
        role="alert"
        tabIndex={-1}
        ref={(element) => element?.focus()}
        className="mb-3 flex flex-wrap items-center gap-3 rounded-md border border-destructive/40 bg-destructive/5 p-3 text-sm"
      >
        <p className="min-w-0 flex-1 basis-64">
          {t(error === 'restore' ? 'editor.restoreFailed' : 'editor.saveFailed')}
        </p>
        <Button variant="outline" size="sm" disabled={busy || saving} onClick={retry}>
          {t(error === 'restore' ? 'editor.retryRestore' : 'editor.retrySave')}
        </Button>
      </div>
    );
  return (
    <div
      role="status"
      aria-live="polite"
      className="mb-3 flex items-center gap-1.5 text-xs text-muted-foreground"
    >
      {saving ? (
        <>
          <Loader2 className="h-3 w-3 animate-spin" aria-hidden />
          {t('saving')}
        </>
      ) : dirty ? (
        t('editor.pendingSave')
      ) : (
        <>
          <Check className="h-3 w-3 text-[var(--pos)]" aria-hidden />
          {lastSavedAt
            ? t('editor.savedAt', {
                time: new Date(lastSavedAt).toLocaleTimeString(i18n.language, {
                  hour: '2-digit',
                  minute: '2-digit',
                }),
              })
            : t('editor.savedDraft')}
        </>
      )}
    </div>
  );
}
