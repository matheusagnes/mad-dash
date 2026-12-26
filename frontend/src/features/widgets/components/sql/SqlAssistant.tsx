/** SQL from words, or without its error. It goes to the editor only when the person takes it. */
import { useId, useState } from 'react';
import { Sparkles } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { ApiError, errorKey } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Label } from '@/shared/ui/label';
import { useSqlDraft } from '../../queries';
import { SqlDiff } from './SqlDiff';

export function SqlAssistant({
  sql,
  error,
  dataSourceUlid,
  onAccept,
}: {
  sql: string;
  /** What the database said of the last run. */
  error: string | null;
  dataSourceUlid: string;
  onAccept: (sql: string) => void;
}) {
  const { t } = useTranslation('sql');
  const { t: tErrors } = useTranslation('errors');
  const id = useId();
  const [open, setOpen] = useState(false);
  const [ask, setAsk] = useState('');
  const draft = useSqlDraft(dataSourceUlid);
  const written = draft.data?.sql;

  const change = (next: boolean) => {
    setOpen(next);
    if (next) return;
    setAsk('');
    draft.reset();
  };
  const send = (fixes: boolean) => {
    if (draft.isPending) return;
    draft.mutate({
      sql,
      ...(ask.trim() ? { ask: ask.trim() } : {}),
      ...(fixes && error ? { error: error.slice(0, 2000) } : {}),
    });
  };

  return (
    <>
      <Button type="button" variant="outline" size="sm" onClick={() => change(true)}>
        <Sparkles aria-hidden className="h-4 w-4" />
        {t(error ? 'assistant.fixOpen' : 'assistant.open')}
      </Button>
      <Dialog open={open} onOpenChange={change}>
        <DialogContent className="max-h-[90dvh] overflow-y-auto sm:max-w-2xl">
          <DialogHeader>
            <DialogTitle>{t('assistant.title')}</DialogTitle>
            <DialogDescription>{t('assistant.sent')}</DialogDescription>
          </DialogHeader>
          {error && (
            <p className="max-h-32 overflow-auto rounded-md bg-muted p-2 font-mono text-xs">
              {error}
            </p>
          )}
          <form
            className="flex flex-col gap-2"
            onSubmit={(event) => {
              event.preventDefault();
              event.stopPropagation();
              send(true);
            }}
          >
            <Label htmlFor={id}>{t(error ? 'assistant.askMore' : 'assistant.ask')}</Label>
            <textarea
              id={id}
              rows={3}
              autoFocus
              maxLength={2000}
              value={ask}
              onChange={(event) => setAsk(event.target.value)}
              placeholder={t('assistant.example')}
              className="w-full rounded-md border border-input bg-background px-3 py-2 text-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            />
            <Button
              type="submit"
              size="sm"
              className="self-start"
              disabled={(ask.trim() === '' && !error) || draft.isPending}
            >
              {t(
                draft.isPending
                  ? 'assistant.writing'
                  : error
                    ? 'assistant.fix'
                    : 'assistant.write',
              )}
            </Button>
          </form>
          {draft.isError && (
            <p role="alert" className="text-sm text-destructive">
              {draft.error instanceof ApiError
                ? tErrors(errorKey(draft.error), { defaultValue: draft.error.message })
                : tErrors('http.unexpected')}
            </p>
          )}
          {written !== undefined && (
            <div role="status" className="flex min-w-0 flex-col gap-2">
              {written === sql ? (
                <p className="text-sm text-muted-foreground">{t('assistant.nothing')}</p>
              ) : (
                <SqlDiff before={sql} after={written} />
              )}
            </div>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => change(false)}>
              {t('assistant.discard')}
            </Button>
            <Button
              type="button"
              disabled={written === undefined || written === sql}
              onClick={() => {
                if (written !== undefined) onAccept(written);
                change(false);
              }}
            >
              {t('assistant.accept')}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}
