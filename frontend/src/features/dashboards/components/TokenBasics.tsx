/** What every token of an embed asks for: how long it lasts and who it is for. */
import { useTranslation } from 'react-i18next';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';

const TTL_OPTIONS = [900, 3600, 86400, 604800] as const;

interface Props {
  ttl: number;
  subject: string;
  onTtl: (ttl: number) => void;
  onSubject: (subject: string) => void;
}

export function TokenBasics({ ttl, subject, onTtl, onSubject }: Props) {
  const { t } = useTranslation('dash');
  return (
    <div className="grid gap-3 sm:grid-cols-2">
      <div className="space-y-1">
        <Label htmlFor="embed-ttl" className="text-xs">
          {t('embedModal.ttl')}
        </Label>
        <select
          id="embed-ttl"
          className="h-8 w-full rounded-md border border-input bg-background px-2 text-xs focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          value={ttl}
          onChange={(e) => onTtl(Number(e.target.value))}
        >
          {TTL_OPTIONS.map((seconds) => (
            <option key={seconds} value={seconds}>
              {t(`embedModal.ttlOptions.${seconds}`)}
            </option>
          ))}
        </select>
      </div>
      <div className="space-y-1">
        <Label htmlFor="embed-subject" className="text-xs">
          {t('embedModal.subject')}
        </Label>
        <Input
          id="embed-subject"
          className="h-8 text-xs"
          placeholder={t('embedModal.subjectPlaceholder')}
          value={subject}
          onChange={(e) => onSubject(e.target.value)}
        />
      </div>
    </div>
  );
}
