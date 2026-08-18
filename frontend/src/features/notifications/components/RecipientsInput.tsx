// Email chips input shared by both notification dialogs.
//
// Chips instead of a comma-separated textarea: the backend validates each
// address individually and reports failures BY INDEX (`recipients.1`), so the
// UI has to have an index-addressable notion of "one recipient" to point at.
// Entries are validated and de-duplicated as they are committed (Enter, comma
// or blur), which keeps a malformed address from reaching the request at all.
import { X } from 'lucide-react';
import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Input } from '@/shared/ui/input';

/** Pragmatic shape check — the server does the authoritative RFC validation. */
export function isEmail(value: string): boolean {
  return /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(value);
}

interface Props {
  value: string[];
  onChange: (recipients: string[]) => void;
  max: number;
  /** Distinguishes the input inside a dialog listing several forms. */
  idPrefix: string;
}

export function RecipientsInput({ value, onChange, max, idPrefix }: Props) {
  const { t } = useTranslation('notifications');
  const [draft, setDraft] = useState('');
  const [error, setError] = useState<string | null>(null);

  const commit = (raw: string) => {
    const candidate = raw.trim().replace(/,$/, '');
    if (candidate === '') return;

    if (!isEmail(candidate)) {
      setError(t('recipients.invalid', { email: candidate }));
      return;
    }
    if (value.includes(candidate)) {
      setDraft('');
      setError(null);
      return;
    }
    if (value.length >= max) {
      setError(t('recipients.tooMany', { max }));
      return;
    }

    onChange([...value, candidate]);
    setDraft('');
    setError(null);
  };

  return (
    <div className="space-y-1.5">
      <label htmlFor={`${idPrefix}-recipient`} className="block text-xs font-medium">
        {t('recipients.label')}
      </label>

      {value.length > 0 && (
        <ul className="flex flex-wrap gap-1">
          {value.map((email) => (
            <li
              key={email}
              className="flex items-center gap-1 rounded-full bg-secondary px-2 py-0.5 text-[11px] font-medium"
            >
              {email}
              <button
                type="button"
                aria-label={t('recipients.remove', { email })}
                onClick={() => onChange(value.filter((one) => one !== email))}
              >
                <X className="h-2.5 w-2.5" />
              </button>
            </li>
          ))}
        </ul>
      )}

      <Input
        id={`${idPrefix}-recipient`}
        type="email"
        className="h-8 text-xs"
        placeholder={t('recipients.placeholder')}
        value={draft}
        onChange={(e) => {
          setDraft(e.target.value);
          if (error !== null) setError(null);
        }}
        onKeyDown={(e) => {
          if (e.key === 'Enter' || e.key === ',') {
            e.preventDefault();
            commit(draft);
          }
        }}
        onBlur={() => commit(draft)}
      />

      <p className="text-[10px] text-muted-foreground">{t('recipients.hint', { max })}</p>
      {error !== null && (
        <p role="alert" className="text-[10px] text-destructive">
          {error}
        </p>
      )}
    </div>
  );
}
