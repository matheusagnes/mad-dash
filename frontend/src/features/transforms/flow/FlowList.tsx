import { Pencil, Trash2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { cn } from '@/lib/cn';
import { Badge } from '@/shared/ui/badge';
import { Button } from '@/shared/ui/button';
import { AddMenu } from './AddMenu';
import { sentence } from './describe';
import { inOrder, type Flow, type StepKind } from './flow';

/** The same flow in words, in the order that the rows go through it. */
export function FlowList({
  flow,
  chosen,
  unfinished,
  onChoose,
  onAdd,
  onRemove,
}: {
  flow: Flow;
  chosen: string | null;
  unfinished: string | null;
  onChoose: (id: string) => void;
  /** Without them the list is only to read. */
  onAdd?: (after: string, kind: StepKind) => void;
  onRemove?: (id: string) => void;
}) {
  const { t } = useTranslation('transforms');
  return (
    <ol aria-label={t('flow.list')} className="flex min-w-0 flex-col gap-2">
      {inOrder(flow).map((block) => (
        <li
          key={block.id}
          className={cn(
            'flex min-w-0 flex-col gap-1 rounded-lg border p-3',
            block.id === chosen ? 'border-primary' : 'border-border',
          )}
        >
          <p className="flex flex-wrap items-center gap-2 text-sm font-medium">
            <span className="min-w-0 break-words">{block.id}</span>
            {block.id === flow.result && <Badge variant="secondary">{t('flow.isResult')}</Badge>}
            {block.id === unfinished && <Badge variant="outline">{t('flow.isUnfinished')}</Badge>}
          </p>
          <p className="break-words text-xs text-muted-foreground">
            {sentence(block, t)}
            {block.from.length > 0 && `. ${t('flow.readsFrom', { what: block.from.join(', ') })}`}
          </p>
          {onAdd && onRemove && (
            <div className="-mx-2 flex flex-wrap">
              <Button
                size="sm"
                variant="ghost"
                aria-pressed={block.id === chosen}
                aria-label={t('flow.edit', { block: block.id })}
                onClick={() => onChoose(block.id)}
              >
                <Pencil aria-hidden className="mr-1 h-3.5 w-3.5" />
                {t(block.kind === 'table' ? 'flow.see' : 'flow.editShort')}
              </Button>
              <AddMenu block={block.id} onAdd={(kind) => onAdd(block.id, kind)} />
              <Button
                size="icon"
                variant="ghost"
                className="h-9 w-9"
                aria-label={t('flow.remove', { block: block.id })}
                onClick={() => onRemove(block.id)}
              >
                <Trash2 aria-hidden className="h-3.5 w-3.5" />
              </Button>
            </div>
          )}
        </li>
      ))}
    </ol>
  );
}
