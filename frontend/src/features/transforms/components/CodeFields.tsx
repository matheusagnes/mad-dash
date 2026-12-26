import { Loader2, Play } from 'lucide-react';
import { useId } from 'react';
import { useTranslation } from 'react-i18next';
import { useSay } from '@/features/lake/lib/say';
import { Button } from '@/shared/ui/button';
import { Label } from '@/shared/ui/label';
import { useTryCode } from '../queries';
import type { Trial } from '../types';
import { useProblem } from './ErrorBox';

const MOST_TABLES = 20;

export const FIRST_CODE = `def transform(TABLE):
    return TABLE
`;

/** The tables that the code reads, the code, and what it does with their first rows. */
export function CodeFields({
  source,
  tables,
  reads,
  code,
  onReads,
  onCode,
  onColumns,
}: {
  source: string;
  tables: string[];
  reads: string[];
  code: string;
  onReads: (reads: string[]) => void;
  onCode: (code: string) => void;
  /** The ones of what the code gave back when somebody tried it. */
  onColumns: (columns: Trial['columns']) => void;
}) {
  const { t } = useTranslation('transforms');
  const id = useId();
  const attempt = useTryCode();
  const problem = useProblem();

  return (
    <div className="flex min-w-0 flex-col gap-4">
      <fieldset className="flex flex-col gap-2">
        <legend className="text-sm font-medium">{t('python.tables')}</legend>
        <p className="text-xs text-muted-foreground">{t('python.tablesHint')}</p>
        <div className="flex max-h-48 flex-wrap gap-x-5 gap-y-2 overflow-y-auto rounded-md border border-border p-3">
          {tables.length === 0 && (
            <p className="text-sm text-muted-foreground">{t('python.noTables')}</p>
          )}
          {tables.map((name) => {
            const chosen = reads.includes(name);
            return (
              <label key={name} className="flex min-w-0 cursor-pointer items-center gap-2 text-sm">
                <input
                  type="checkbox"
                  className="accent-primary"
                  checked={chosen}
                  disabled={!chosen && reads.length >= MOST_TABLES}
                  onChange={() =>
                    onReads(chosen ? reads.filter((one) => one !== name) : [...reads, name])
                  }
                />
                <span className="break-all">{name}</span>
              </label>
            );
          })}
        </div>
      </fieldset>
      <div className="flex min-w-0 flex-col gap-1.5">
        <Label htmlFor={id}>{t('python.code')}</Label>
        <textarea
          id={id}
          rows={14}
          maxLength={100_000}
          spellCheck={false}
          autoCapitalize="off"
          autoCorrect="off"
          aria-describedby={`${id}-hint`}
          value={code}
          className="w-full rounded-md border border-input bg-background px-3 py-2 font-mono text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          onChange={(event) => onCode(event.target.value)}
        />
        <p id={`${id}-hint`} className="text-xs text-muted-foreground">
          {t('python.codeHint', { tables: reads.join(', ') || '…' })}
        </p>
      </div>
      <div className="flex flex-wrap items-center gap-3">
        <Button
          size="sm"
          variant="outline"
          disabled={reads.length === 0 || code.trim() === '' || attempt.isPending}
          onClick={() =>
            attempt.mutate(
              { dataSourceUlid: source, code, reads },
              { onSuccess: (trial) => trial.failure === null && onColumns(trial.columns) },
            )
          }
        >
          {attempt.isPending ? (
            <Loader2 aria-hidden className="h-4 w-4 animate-spin" />
          ) : (
            <Play aria-hidden className="h-4 w-4" />
          )}
          {t('python.try')}
        </Button>
        <span className="text-xs text-muted-foreground">{t('python.tryHint')}</span>
      </div>
      {attempt.isError && (
        <p role="alert" className="text-sm font-medium text-destructive">
          {problem(attempt.error)}
        </p>
      )}
      {attempt.data && <TrialResult trial={attempt.data} />}
    </div>
  );
}

function TrialResult({ trial }: { trial: Trial }) {
  const { t } = useTranslation('transforms');
  const { t: tErrors } = useTranslation('errors');
  const say = useSay();

  return (
    <div role="status" className="flex min-w-0 flex-col gap-3">
      {trial.failure ? (
        <div className="flex flex-col gap-2 rounded-lg border border-destructive/50 p-3 text-sm">
          <p className="font-medium text-destructive">
            {tErrors(trial.failure.code)}{' '}
            {trial.failure.line > 0 && t('python.line', { line: trial.failure.line })}
          </p>
          <Output text={trial.failure.message} />
        </div>
      ) : (
        <>
          <p className="text-sm">{t('python.gave', { rows: say.rows(trial.count) })}</p>
          <div
            className="max-h-80 overflow-auto rounded-md border border-border"
            tabIndex={0}
            role="region"
            aria-label={t('python.result')}
          >
            <table className="w-full text-left text-xs">
              <thead className="sticky top-0 bg-muted">
                <tr>
                  {trial.columns.map((column) => (
                    <th key={column.name} scope="col" className="whitespace-nowrap px-3 py-2">
                      {column.name}{' '}
                      <span className="font-normal text-muted-foreground">{column.type}</span>
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {trial.rows.map((row, at) => (
                  <tr key={at} className="border-t border-border">
                    {row.map((cell, column) => (
                      <td key={column} className="max-w-64 truncate px-3 py-1.5 tabular-nums">
                        {cell === null ? '—' : String(cell)}
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      )}
      {trial.said.trim() !== '' && (
        <div className="flex flex-col gap-1">
          <p className="text-xs font-medium">{t('python.printed')}</p>
          <Output text={trial.said} />
        </div>
      )}
    </div>
  );
}

export function Output({ text }: { text: string }) {
  return (
    <pre
      tabIndex={0}
      className="max-h-60 overflow-auto whitespace-pre-wrap break-words rounded bg-muted p-2 font-mono text-xs"
    >
      {text}
    </pre>
  );
}
