import { Trash2 } from 'lucide-react';
import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { NativeSelect } from '@/features/datasets/components/NativeSelect';
import { Button } from '@/shared/ui/button';
import { Input } from '@/shared/ui/input';
import { Label } from '@/shared/ui/label';
import { AddMenu } from './AddMenu';
import { BlockFields } from './BlockFields';
import { BlockRows } from './BlockRows';
import type { Known } from './columns';
import { connect, edit, find, isInText, readable, rename, type Flow, type StepKind } from './flow';

const LONGEST = 63;

/** What a block does, to read and to change. */
export function BlockPanel({
  source,
  flow,
  id,
  columnsOf,
  onChange,
  onChoose,
  onAdd,
  onRemove,
}: {
  source: string;
  flow: Flow;
  id: string;
  columnsOf: (id: string) => Known[] | null;
  onChange: (flow: Flow) => void;
  onChoose: (id: string) => void;
  onAdd: (after: string, kind: StepKind) => void;
  onRemove: (id: string) => void;
}) {
  const { t } = useTranslation('transforms');
  const field = useId();
  const block = find(flow, id);
  const [name, setName] = useState(id);
  if (!block) return null;
  const isTable = block.kind === 'table';
  const isKept = isInText(flow, id);
  const isTaken = name.trim() === '' || (find(flow, name.trim()) ?? block) !== block;

  const keepName = () => {
    if (isTaken || name.trim() === id) {
      setName(id);
      return;
    }
    onChange(rename(flow, id, name.trim()));
    onChoose(name.trim());
  };
  const places = block.kind === 'join' ? [0, 1] : [0];

  return (
    <section
      aria-label={t('flow.block', { block: id })}
      className="flex min-w-0 flex-col gap-4 rounded-lg border border-border p-4"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="min-w-0 break-words text-sm font-semibold">
          {t(`flow.kinds.${block.kind}`)}
          {isTable && `: ${id}`}
        </h3>
        <div className="flex flex-wrap gap-1">
          <AddMenu block={id} onAdd={(kind) => onAdd(id, kind)} />
          {flow.result !== id && (
            <Button size="sm" variant="ghost" onClick={() => onChange({ ...flow, result: id })}>
              {t('flow.makeResult')}
            </Button>
          )}
          <Button size="sm" variant="ghost" onClick={() => onRemove(id)}>
            <Trash2 aria-hidden className="mr-1 h-3.5 w-3.5" />
            {t('flow.removeShort')}
          </Button>
        </div>
      </div>

      {isTable ? (
        <p className="text-xs text-muted-foreground">
          {t('flow.columnsAre', {
            what: (columnsOf(id) ?? []).map((column) => column.name).join(', ') || '…',
          })}
        </p>
      ) : (
        <>
          <div className="grid gap-3 sm:grid-cols-2">
            <div className="flex min-w-0 flex-col gap-1.5">
              <Label htmlFor={`${field}-name`}>{t('flow.name')}</Label>
              <Input
                id={`${field}-name`}
                maxLength={LONGEST}
                value={name}
                readOnly={isKept}
                aria-invalid={isTaken}
                aria-describedby={isKept || isTaken ? `${field}-name-hint` : undefined}
                onChange={(event) => setName(event.target.value)}
                onBlur={keepName}
                onKeyDown={(event) => event.key === 'Enter' && keepName()}
              />
              {(isKept || isTaken) && (
                <p id={`${field}-name-hint`} className="text-xs text-muted-foreground">
                  {t(isKept ? 'flow.nameInText' : 'flow.nameTaken')}
                </p>
              )}
            </div>
            {block.kind !== 'sql' &&
              places.map((place) => (
                <div key={place} className="flex min-w-0 flex-col gap-1.5">
                  <Label htmlFor={`${field}-from-${place}`}>
                    {t(place === 0 ? 'flow.reads' : 'flow.joinsWith')}
                  </Label>
                  <NativeSelect
                    id={`${field}-from-${place}`}
                    className="w-full"
                    value={block.from[place] ?? ''}
                    onChange={(event) => onChange(connect(flow, id, place, event.target.value))}
                  >
                    <option value="" disabled>
                      {t('flow.choose')}
                    </option>
                    {readable(flow, id).map((one) => (
                      <option key={one.id} value={one.id}>
                        {one.id}
                      </option>
                    ))}
                  </NativeSelect>
                </div>
              ))}
          </div>
          <BlockFields
            block={block}
            before={block.from[0] ? columnsOf(block.from[0]) : null}
            beside={block.from[1] ? columnsOf(block.from[1]) : null}
            onChange={(edited) => onChange(edit(flow, id, edited))}
          />
        </>
      )}
      <BlockRows source={source} flow={flow} id={id} />
    </section>
  );
}
