/** Where a person writes the code of a card, tries it, and lets it run for who reads it. */
import { type ReactNode, useId, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { errorText } from '@/lib/error-text';
import { OwnFrame, type OwnState } from '@/shared/own/OwnFrame';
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
import { useAllowOwnCode, useOwnCodeSetting } from './api';
import { OwnCodeSign } from './OwnCodeSign';

/** The same limit as in the server, in bytes. */
const MAX_BYTES = 100_000;

interface Props {
  title: string;
  code: string;
  example: string;
  state: OwnState;
  /** Fields of this kind of card, over the code. */
  children?: ReactNode;
  canSave?: boolean;
  onSave: (code: string) => void;
  onClose: () => void;
}

export function OwnCodeDialog({
  title,
  code,
  example,
  state,
  children,
  canSave = true,
  onSave,
  onClose,
}: Props) {
  const { t } = useTranslation('owncode');
  const id = useId();
  const file = useRef<HTMLInputElement>(null);
  const setting = useOwnCodeSetting();
  const allow = useAllowOwnCode();
  const [text, setText] = useState(code || example);
  const [tried, setTried] = useState<string | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const isLong = new TextEncoder().encode(text).length > MAX_BYTES;
  const isOff = setting.data?.enabled === false;

  const save = () =>
    allow.mutate(text, {
      onSuccess: () => {
        onSave(text);
        onClose();
      },
    });

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[92vh] max-w-4xl overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>{t('dialog.hint')}</DialogDescription>
        </DialogHeader>
        {isOff && (
          <p role="status" className="rounded-md border bg-muted/40 p-3 text-sm">
            {t('dialog.off')}
          </p>
        )}
        {children}
        <div className="grid min-w-0 gap-4 md:grid-cols-2">
          <div className="flex min-w-0 flex-col gap-1.5">
            <div className="flex items-center justify-between gap-2">
              <Label htmlFor={`${id}-code`}>{t('dialog.code')}</Label>
              <Button type="button" variant="ghost" size="sm" onClick={() => file.current?.click()}>
                {t('dialog.file')}
              </Button>
              <input
                ref={file}
                type="file"
                accept=".html,.htm,text/html"
                className="hidden"
                aria-label={t('dialog.file')}
                onChange={(event) => {
                  const [chosen] = event.target.files ?? [];
                  event.target.value = '';
                  if (chosen) void chosen.text().then(setText);
                }}
              />
            </div>
            <textarea
              id={`${id}-code`}
              value={text}
              spellCheck={false}
              autoComplete="off"
              aria-invalid={isLong}
              aria-describedby={isLong ? `${id}-long` : undefined}
              onChange={(event) => setText(event.target.value)}
              className="h-72 w-full resize-y rounded-md border border-input bg-background p-2 font-mono text-xs leading-relaxed focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            />
            {isLong && (
              <p id={`${id}-long`} role="alert" className="text-sm text-destructive">
                {t('dialog.long')}
              </p>
            )}
          </div>
          <div className="flex min-w-0 flex-col gap-1.5">
            <div className="flex items-center justify-between gap-2">
              <span className="text-sm font-medium">{t('dialog.preview')}</span>
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={isLong || text.trim() === ''}
                onClick={() => {
                  setProblem(null);
                  setTried(text);
                }}
              >
                {t('dialog.try')}
              </Button>
            </div>
            <div className="h-72 overflow-hidden rounded-md border bg-card p-2">
              {tried === null ? (
                <p className="grid h-full place-items-center text-center text-sm text-muted-foreground">
                  {t('dialog.untried')}
                </p>
              ) : (
                <OwnFrame
                  code={tried}
                  title={t('dialog.preview')}
                  state={state}
                  onError={setProblem}
                />
              )}
            </div>
            {problem !== null && (
              <p role="alert" className="break-words font-mono text-xs text-destructive">
                {problem}
              </p>
            )}
          </div>
        </div>
        {code !== '' && <OwnCodeSign code={code} />}
        {allow.isError && (
          <p role="alert" className="text-sm text-destructive">
            {errorText(allow.error, t('failed'))}
          </p>
        )}
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('common:cancel')}
          </Button>
          <Button
            type="button"
            disabled={!canSave || isOff || isLong || text.trim() === '' || allow.isPending}
            onClick={save}
          >
            {t('dialog.save')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
