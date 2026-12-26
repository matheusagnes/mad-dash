// The numbers of one point broken by several groups at once, and compared with everything
// that is not in it.
import { useMemo } from 'react';
import { useTranslation } from 'react-i18next';
import { BlockRenderer } from '@/shared/blocks/BlockRenderer';
import { compared, type Group, groupName, type Point } from '@/shared/points/points';
import { opened, type Step } from '@/shared/table/reading';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/shared/ui/dialog';
import { Skeleton } from '@/shared/ui/skeleton';
import type { Asked } from '../lib/reader';
import { useWidgetRender } from '../queries';
import type { AskedWidget } from '../api';

/** Each group is two questions, and there is a limit of them for each minute. */
const MOST = 4;

interface Props {
  name: string;
  point: Point;
  groups: Group[];
  asked: Asked & Pick<AskedWidget, 'reading'>;
  onClose: () => void;
}

export function PointXray({ name, point, groups, asked, onClose }: Props) {
  const { t } = useTranslation('dash');
  const { t: tPoints } = useTranslation('points');
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90dvh] max-w-5xl overflow-y-auto">
        <DialogHeader className="pr-10">
          <DialogTitle className="break-words">
            {t('xray.title', { point: point.label })}
          </DialogTitle>
          <DialogDescription>{t('xray.hint', { name })}</DialogDescription>
        </DialogHeader>
        {groups.slice(0, MOST).map((group) => {
          const by = { field: group.field, ...(group.bucket ? { bucket: group.bucket } : {}) };
          const label = groupName(tPoints, group.label, group.bucket);
          return (
            <section key={`${group.field} ${group.bucket}`} aria-label={label}>
              <h3 className="mb-2 text-sm font-semibold">{label}</h3>
              <div className="grid gap-3 md:grid-cols-2">
                <Part asked={asked} title={t('xray.inside')} step={{ at: point.at, by }} />
                <Part asked={asked} title={t('xray.compared')} step={{ at: point.at, rest: by }} />
              </div>
            </section>
          );
        })}
      </DialogContent>
    </Dialog>
  );
}

function Part({ asked, title, step }: { asked: Props['asked']; title: string; step: Step }) {
  const { t } = useTranslation('dash');
  const { t: tPoints } = useTranslation('points');
  const { widget, params, paramsKey, dashUlid, mode, filters, reading = {} } = asked;
  const query = useWidgetRender(
    widget,
    params,
    paramsKey,
    dashUlid,
    mode,
    filters,
    opened(reading, step),
  );
  const block = query.data?.block;
  const isComparison = step.rest !== undefined;
  const drawn = useMemo(
    () => (block && isComparison ? compared(block, tPoints) : block),
    [block, isComparison, tPoints],
  );
  return (
    <figure className="flex min-w-0 flex-col rounded-lg border bg-card">
      <figcaption className="px-3 pt-2 text-xs text-muted-foreground">{title}</figcaption>
      <div className="cell-block md-blocks h-64 overflow-hidden">
        {query.isPending && <Skeleton className="m-3 flex-1" />}
        {query.isError && (
          <p role="alert" className="p-3 text-xs text-muted-foreground">
            {t('widget.error')}
          </p>
        )}
        {query.data && query.data.meta.rowCount === 0 && (
          <p className="p-3 text-xs text-muted-foreground">{t('help:empty.widgetRows.noData')}</p>
        )}
        {drawn && query.data?.meta.rowCount !== 0 && <BlockRenderer block={drawn} />}
      </div>
    </figure>
  );
}
