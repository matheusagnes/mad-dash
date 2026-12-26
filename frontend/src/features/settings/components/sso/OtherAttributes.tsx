import { Plus, Trash2 } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';

const NAME = /^[a-z][a-z0-9_]{0,63}$/;

/** Which attributes of the provider the access rules may use, and their names here. */
export function OtherAttributes({
  value,
  onChange,
}: {
  value: Record<string, string>;
  onChange: (value: Record<string, string>) => void;
}) {
  const { t } = useTranslation('settings');
  const [ours, setOurs] = useState('');
  const [theirs, setTheirs] = useState('');
  const wrong = ours !== '' && (!NAME.test(ours) || ours in value);
  return (
    <div role="group" aria-labelledby="sso-others" className="mt-2 flex flex-col gap-2">
      <p id="sso-others" className="text-sm">
        {t('sso.form.others.title')}
      </p>
      <p className="text-xs text-muted-foreground">{t('sso.form.others.hint')}</p>
      <ul className="flex flex-col gap-2">
        {Object.entries(value).map(([name, provider]) => (
          <li key={name} className="flex items-center gap-2 text-xs">
            <span className="min-w-0 flex-1 break-all rounded-md border bg-secondary/30 px-2 py-1.5 font-mono">
              {name} = {provider}
            </span>
            <Button
              type="button"
              variant="ghost"
              size="sm"
              aria-label={t('sso.form.others.remove', { name })}
              onClick={() =>
                onChange(Object.fromEntries(Object.entries(value).filter(([key]) => key !== name)))
              }
            >
              <Trash2 aria-hidden className="h-3.5 w-3.5" />
            </Button>
          </li>
        ))}
      </ul>
      <div className="flex flex-wrap items-center gap-2">
        <Input
          className="min-w-0 flex-1 basis-40 font-mono text-[11px]"
          aria-label={t('sso.form.others.ours')}
          aria-invalid={wrong}
          placeholder="seller_code"
          value={ours}
          onChange={(event) => setOurs(event.target.value.trim())}
        />
        <Input
          className="min-w-0 flex-1 basis-40 font-mono text-[11px]"
          aria-label={t('sso.form.others.theirs')}
          placeholder="employeeNumber"
          value={theirs}
          onChange={(event) => setTheirs(event.target.value)}
        />
        <Button
          type="button"
          size="sm"
          variant="secondary"
          disabled={!ours || wrong || theirs.trim() === ''}
          onClick={() => {
            onChange({ ...value, [ours]: theirs.trim() });
            setOurs('');
            setTheirs('');
          }}
        >
          <Plus aria-hidden className="h-3.5 w-3.5" /> {t('sso.form.others.add')}
        </Button>
      </div>
      {wrong && <p className="text-xs text-destructive">{t('attributes.nameHint')}</p>}
    </div>
  );
}
