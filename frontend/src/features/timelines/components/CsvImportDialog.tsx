/**
 * Bulk import into one timeline: paste a CSV, or drop the file.
 *
 * Release notes and campaign calendars already live in a spreadsheet, so the
 * fastest path is not a form — it is a paste. The server reads the header in
 * three languages, sniffs `,` vs `;`, and reports rows it could not read WITH
 * their line numbers instead of dropping them silently; this dialog shows that
 * report rather than a bare "N imported".
 *
 * The editable body is its OWN component, mounted only while the dialog is
 * open, so "clear the textarea when it reopens" is a fresh mount rather than a
 * state reset inside an effect.
 */
import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/shared/ui/button';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import type { ImportResult } from '../types';

export function CsvImportDialog({
  open,
  timelineName,
  pending,
  result,
  onOpenChange,
  onSubmit,
}: {
  open: boolean;
  timelineName: string;
  pending: boolean;
  /** Set after a run; the dialog then shows the report instead of the field. */
  result: ImportResult | null;
  onOpenChange: (open: boolean) => void;
  onSubmit: (csv: string) => void;
}) {
  const { t } = useTranslation('timelines');

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{t('import.title', { name: timelineName })}</DialogTitle>
          <DialogDescription>{t('import.description')}</DialogDescription>
        </DialogHeader>

        {result ? (
          <Report result={result} />
        ) : (
          open && <Paster pending={pending} onCancel={() => onOpenChange(false)} onSubmit={onSubmit} />
        )}

        {result && (
          <DialogFooter>
            <Button variant="outline" onClick={() => onOpenChange(false)}>
              {t('common:close')}
            </Button>
          </DialogFooter>
        )}
      </DialogContent>
    </Dialog>
  );
}

function Report({ result }: { result: ImportResult }) {
  const { t } = useTranslation('timelines');

  return (
    <div className="flex flex-col gap-2">
      <p className="text-sm font-medium">{t('import.imported', { count: result.imported })}</p>
      {result.skipped.length > 0 && (
        <div className="rounded border border-border bg-secondary/40 p-2">
          <p className="text-xs font-medium">
            {t('import.skipped', { count: result.skipped.length })}
          </p>
          <ul className="mt-1 max-h-40 overflow-auto text-xs text-muted-foreground">
            {result.skipped.map((row) => (
              <li key={row.line}>
                {t('import.skippedRow', {
                  line: row.line,
                  reason: t(`import.reason.${row.reason}`),
                })}
              </li>
            ))}
          </ul>
        </div>
      )}
    </div>
  );
}

function Paster({
  pending,
  onCancel,
  onSubmit,
}: {
  pending: boolean;
  onCancel: () => void;
  onSubmit: (csv: string) => void;
}) {
  const { t } = useTranslation('timelines');
  const [csv, setCsv] = useState('');
  const fileRef = useRef<HTMLInputElement | null>(null);

  const readFile = (file: File | undefined) => {
    if (!file) return;
    const reader = new FileReader();
    reader.onload = () => setCsv(String(reader.result ?? ''));
    reader.readAsText(file);
  };

  return (
    <>
      <div className="flex flex-col gap-2">
        <textarea
          className="min-h-40 w-full rounded-md border border-input bg-background p-2 font-mono text-xs"
          value={csv}
          placeholder={'data,titulo\n2026-08-14,v4.2\n2026-08-20,Campanha de inverno'}
          onChange={(e) => setCsv(e.target.value)}
        />
        <div className="flex items-center gap-2">
          <input
            ref={fileRef}
            type="file"
            accept=".csv,text/csv"
            className="hidden"
            onChange={(e) => readFile(e.target.files?.[0])}
          />
          <Button variant="outline" size="sm" onClick={() => fileRef.current?.click()}>
            {t('import.chooseFile')}
          </Button>
          <span className="text-xs text-muted-foreground">{t('import.columns')}</span>
        </div>
      </div>

      <DialogFooter>
        <Button variant="outline" onClick={onCancel}>
          {t('common:cancel')}
        </Button>
        <Button disabled={pending || csv.trim() === ''} onClick={() => onSubmit(csv)}>
          {t('import.action')}
        </Button>
      </DialogFooter>
    </>
  );
}
