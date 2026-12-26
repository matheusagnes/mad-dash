/** What a dashboard in the whole screen still has: when it refreshes, its tabs and the way out. */
import { Minimize2, GalleryHorizontal } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/shared/ui/button';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/shared/ui/select';
import { RefreshIntervalSelect } from './RefreshIntervalSelect';

const OFF = 'off';
/** Seconds that a tab stays. */
const TURNS = [10, 30, 60, 300] as const;

interface Props {
  name: string;
  refreshS: number | null;
  onRefresh: (seconds: number | null) => void;
  /** Null for a dashboard without other tabs. */
  turnS: number | null;
  onTurn?: (seconds: number | null) => void;
  onStop: () => void;
}

export function PresentingBar({ name, refreshS, onRefresh, turnS, onTurn, onStop }: Props) {
  const { t } = useTranslation('dash');

  return (
    <div className="mb-3 flex flex-wrap items-center gap-2">
      <h1 title={name} className="min-w-0 flex-1 truncate text-lg font-bold">
        {name}
      </h1>
      <RefreshIntervalSelect value={refreshS} onChange={onRefresh} />
      {onTurn && (
        <Select
          value={turnS === null ? OFF : String(turnS)}
          onValueChange={(next) => onTurn(next === OFF ? null : Number(next))}
        >
          <SelectTrigger className="h-9 w-auto gap-2" aria-label={t('present.turnLabel')}>
            <GalleryHorizontal
              className="h-4 w-4 shrink-0 text-muted-foreground"
              aria-hidden="true"
            />
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={OFF}>{t('present.noTurn')}</SelectItem>
            {TURNS.map((seconds) => (
              <SelectItem key={seconds} value={String(seconds)}>
                {seconds < 60
                  ? t('present.turnSeconds', { count: seconds })
                  : t('present.turnMinutes', { count: seconds / 60 })}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      )}
      <Button variant="outline" onClick={onStop} title={t('present.stopHint')}>
        <Minimize2 className="h-4 w-4" aria-hidden /> {t('present.stop')}
      </Button>
    </div>
  );
}
