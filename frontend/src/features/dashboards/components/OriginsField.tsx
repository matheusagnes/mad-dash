/** The sites that may show something inside of them. */
import { X } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';

interface Props {
  hint: string;
  origins: string[];
  disabled?: boolean;
  onChange: (origins: string[]) => void;
}

export function OriginsField({ hint, origins, disabled = false, onChange }: Props) {
  const { t } = useTranslation('dash');
  const [draft, setDraft] = useState('');

  const add = () => {
    const value = draft.trim().replace(/\/+$/, '');
    if (!value || origins.includes(value)) return;
    onChange([...origins, value]);
    setDraft('');
  };

  return (
    <div className="space-y-1.5">
      <p className="text-xs font-medium">{t('shareModal.originsLabel')}</p>
      <p className="text-[10px] text-muted-foreground">{hint}</p>
      <div className="flex flex-wrap gap-1">
        {origins.map((origin) => (
          <span
            key={origin}
            className="flex max-w-full items-center gap-1 rounded-full bg-secondary px-2 py-0.5 font-mono text-[10px] font-medium"
          >
            <span className="truncate">{origin}</span>
            <button
              type="button"
              disabled={disabled}
              aria-label={t('shareModal.removeOrigin', { origin })}
              onClick={() => onChange(origins.filter((o) => o !== origin))}
            >
              <X className="h-2.5 w-2.5" />
            </button>
          </span>
        ))}
      </div>
      <div className="flex items-center gap-1">
        <Input
          aria-label={t('shareModal.originInput')}
          placeholder="https://app.example.com"
          className="h-8 text-xs"
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter') {
              e.preventDefault();
              add();
            }
          }}
        />
        <Button variant="outline" size="sm" className="h-8" disabled={disabled} onClick={add}>
          {t('shareModal.addOrigin')}
        </Button>
      </div>
    </div>
  );
}
