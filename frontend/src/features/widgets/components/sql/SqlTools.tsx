/** What helps to write, in every editor of SQL: the layout of the text and the assistant. */
import { WandSparkles } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { ApiError } from '@/lib/http';
import { Button } from '@/shared/ui/button';
import { toast } from '@/shared/ui/sonner';
import { formatSql } from '../../lib/sql-format';
import { SqlAssistant } from './SqlAssistant';

export function SqlTools({
  value,
  onChange,
  engine,
  dataSourceUlid,
  error,
}: {
  value: string;
  onChange: (sql: string) => void;
  engine: string | null;
  dataSourceUlid: string | null;
  /** Of the last run. */
  error: unknown;
}) {
  const { t } = useTranslation('sql');
  const driver = error instanceof ApiError ? error.details?.driverMessage : undefined;

  const layOut = async () => {
    try {
      const laidOut = await formatSql(value, engine);
      if (laidOut !== value) onChange(laidOut);
    } catch {
      toast.error(t('format.failed'));
    }
  };

  return (
    <>
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={value.trim() === ''}
        onClick={() => void layOut()}
      >
        <WandSparkles aria-hidden className="h-4 w-4" />
        {t('format.action')}
      </Button>
      {dataSourceUlid && (
        <SqlAssistant
          sql={value}
          error={
            typeof driver === 'string' ? driver : error instanceof ApiError ? error.message : null
          }
          dataSourceUlid={dataSourceUlid}
          onAccept={onChange}
        />
      )}
    </>
  );
}
