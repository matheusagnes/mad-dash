import { useTranslation } from 'react-i18next';
import { Link, useSearchParams } from 'react-router';
import type { AskedQuestion } from '@/features/transforms/types';
import { Button } from '@/shared/ui/button';
import { saveSpec } from '../lib/question-spec';
import type { ExploreQuestion } from '../types';

/** The table of the lake that somebody came to change the question of, in the address. */
export const TABLE_PARAM = 'generated';

/** Takes the question back to the table that it came from. Only there is it saved. */
export function BackToTable({ question, canUse }: { question: ExploreQuestion; canUse: boolean }) {
  const { t } = useTranslation('explore');
  const [params] = useSearchParams();
  const table = params.get(TABLE_PARAM);
  if (!table) return null;
  const { datasetUlid } = question.source;
  const address = `/transforms/${encodeURIComponent(table)}/edit`;
  const asked: AskedQuestion | null =
    datasetUlid && canUse ? { datasetUlid, spec: saveSpec(question) } : null;
  return (
    <div className="flex flex-wrap items-center gap-3 rounded-lg border border-border bg-muted/40 p-3 text-sm">
      <p className="min-w-0 flex-1">{t('table.changing')}</p>
      <Button asChild size="sm" variant="ghost">
        <Link to={address}>{t('table.leave')}</Link>
      </Button>
      {asked && (
        <Button asChild size="sm">
          <Link to={address} state={asked}>
            {t('table.use')}
          </Link>
        </Button>
      )}
    </div>
  );
}
