import { useTranslation } from 'react-i18next';
import { useCopy } from '@/lib/clipboard';
import { Button } from '@/shared/ui/button';

/** Shown once. `onDone` is the person saying that they kept them. */
export function RecoveryCodes({ codes, onDone }: { codes: string[]; onDone: () => void }) {
  const { t } = useTranslation('account');
  const { copied, copy } = useCopy();
  const text = codes.join('\n');

  return (
    <div className="flex max-w-md flex-col gap-4">
      <div role="status">
        <h4 className="text-sm font-semibold">{t('factor.codesTitle')}</h4>
        <p className="text-sm text-muted-foreground">{t('factor.codesHint')}</p>
      </div>
      <ul
        aria-label={t('factor.codesTitle')}
        className="grid grid-cols-1 gap-x-6 gap-y-1 rounded-lg border bg-muted/40 p-4 font-mono text-sm min-[420px]:grid-cols-2"
      >
        {codes.map((code) => (
          <li key={code}>{code}</li>
        ))}
      </ul>
      <div className="flex flex-wrap gap-2">
        <Button autoFocus variant="outline" onClick={() => void copy(text)}>
          {t(copied ? 'factor.copied' : 'factor.copy')}
        </Button>
        <Button asChild variant="outline">
          <a
            href={`data:text/plain;charset=utf-8,${encodeURIComponent(`${text}\n`)}`}
            download="mad-dash-recovery-codes.txt"
          >
            {t('factor.download')}
          </a>
        </Button>
        <Button onClick={onDone}>{t('factor.kept')}</Button>
      </div>
    </div>
  );
}
