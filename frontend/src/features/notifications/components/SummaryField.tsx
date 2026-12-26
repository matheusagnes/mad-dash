// The text that opens a message, the same in every channel. A name between braces becomes a
// number when it is sent, and the server says which names there are.
import { useMutation } from '@tanstack/react-query';
import { Loader2 } from 'lucide-react';
import { useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { errorText } from '@/lib/error-text';
import { Button } from '@/shared/ui/button';
import { Label } from '@/shared/ui/label';
import type { Said } from '../types';

const LONGEST = 1500;

interface Props {
  idPrefix: string;
  value: string;
  onChange: (summary: string) => void;
  /** What it would say now. Nothing means that there is no number to show. */
  preview: (summary: string) => Promise<Said | undefined>;
  /** Why there is nothing to ask yet. */
  blocked?: string;
}

export function SummaryField({ idPrefix, value, onChange, preview, blocked }: Props) {
  const { t } = useTranslation('notifications');
  const area = useRef<HTMLTextAreaElement>(null);
  const said = useMutation({ mutationFn: async (text: string) => (await preview(text)) ?? null });
  const isCurrent = said.isSuccess && said.variables === value;

  const insert = (name: string) => {
    const at = area.current?.selectionStart ?? value.length;
    const end = area.current?.selectionEnd ?? at;
    onChange(`${value.slice(0, at)}{{${name}}}${value.slice(end)}`.slice(0, LONGEST));
    area.current?.focus();
  };

  return (
    <div className="space-y-1.5">
      <Label htmlFor={`${idPrefix}-summary`} className="text-xs">
        {t('summary.label')}
      </Label>
      <textarea
        ref={area}
        id={`${idPrefix}-summary`}
        className="min-h-20 w-full rounded-md border border-input bg-background px-2 py-1.5 text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        maxLength={LONGEST}
        placeholder={t('summary.placeholder')}
        aria-describedby={`${idPrefix}-summary-hint`}
        value={value}
        onChange={(e) => onChange(e.target.value)}
      />
      <p id={`${idPrefix}-summary-hint`} className="text-[10px] text-muted-foreground">
        {t('summary.hint')}
      </p>
      <div className="flex flex-wrap items-center gap-2">
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={said.isPending || blocked !== undefined}
          onClick={() => said.mutate(value)}
        >
          {said.isPending && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
          {t('summary.preview')}
        </Button>
        {said.data && said.data.tokens.length > 0 && (
          <select
            aria-label={t('summary.insert')}
            className="h-8 min-w-0 max-w-full flex-1 rounded-md border border-input bg-background px-2 text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
            value=""
            onChange={(e) => insert(e.target.value)}
          >
            <option value="" disabled>
              {t('summary.insert')}
            </option>
            {said.data.tokens.map(({ name, text }) => (
              <option key={name} value={name}>
                {text === '' ? name : `${name}: ${text}`}
              </option>
            ))}
          </select>
        )}
      </div>
      {blocked && <p className="text-[10px] text-muted-foreground">{blocked}</p>}
      {said.isError && (
        <p role="alert" className="text-xs text-destructive">
          {errorText(said.error, t('summary.failed'))}
        </p>
      )}
      <div role="status">
        {isCurrent && said.data === null && (
          <p className="text-xs text-muted-foreground">{t('summary.noNumbers')}</p>
        )}
        {isCurrent && said.data && said.data.text !== '' && (
          <p className="whitespace-pre-line break-words rounded-md border bg-muted/40 p-2.5 text-xs">
            {said.data.text}
          </p>
        )}
        {isCurrent && said.data && said.data.missing.length > 0 && (
          <p className="mt-1 text-xs text-amber-700 dark:text-amber-400">
            {t('summary.missing', { names: said.data.missing.join(', ') })}
          </p>
        )}
      </div>
    </div>
  );
}
