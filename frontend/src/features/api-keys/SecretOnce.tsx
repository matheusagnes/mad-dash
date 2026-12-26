import { useTranslation } from 'react-i18next';
import { useCopy } from '@/lib/clipboard';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';

/** The secret of a key, which nobody can read again. */
export function SecretOnce({ secret, onClose }: { secret: string; onClose: () => void }) {
  const { t } = useTranslation('apiKeys');
  const { copied, copy } = useCopy();
  return (
    <div className="flex flex-col gap-4">
      <div className="flex items-center gap-2">
        <Input
          readOnly
          autoFocus
          aria-label={t('secret')}
          className="font-mono text-xs"
          value={secret}
          onFocus={(event) => event.currentTarget.select()}
        />
        <Button variant="outline" onClick={() => void copy(secret)}>
          {t(copied ? 'copied' : 'copy')}
        </Button>
      </div>
      <Button onClick={onClose}>{t('done')}</Button>
    </div>
  );
}
